-- Attendance is private to the API role. Rollback is destructive after use:
-- export attendance_occurrences, attendance_records and attendance_audit first;
-- remove the session guard and then drop these tables/functions and policies.
begin;

create table app.attendance_occurrences (
  id uuid primary key default gen_random_uuid(),
  organization_id uuid not null,
  training_group_id uuid not null,
  session_date date not null,
  extraordinary_session_id uuid references app.training_sessions(id) on delete restrict,
  original_starts_at timestamptz not null,
  original_ends_at timestamptz not null,
  original_location text,
  created_at timestamptz not null default now(),
  unique (organization_id, id),
  foreign key (organization_id, training_group_id)
    references app.training_groups (organization_id, id) on delete restrict,
  check (original_starts_at < original_ends_at)
);
create unique index attendance_occurrences_recurring_unique
  on app.attendance_occurrences (organization_id, training_group_id, session_date)
  where extraordinary_session_id is null;
create unique index attendance_occurrences_extraordinary_unique
  on app.attendance_occurrences (organization_id, extraordinary_session_id)
  where extraordinary_session_id is not null;

create table app.attendance_records (
  organization_id uuid not null,
  occurrence_id uuid not null,
  athlete_profile_id uuid not null references app.athlete_profiles(id) on delete restrict,
  status text not null check (status in ('present', 'absent', 'excused')),
  version bigint not null check (version > 0),
  updated_by_profile_id uuid not null references app.profiles(id) on delete restrict,
  updated_at timestamptz not null default now(),
  primary key (organization_id, occurrence_id, athlete_profile_id),
  foreign key (organization_id, occurrence_id)
    references app.attendance_occurrences (organization_id, id) on delete restrict
);
create index attendance_records_athlete_idx
  on app.attendance_records (organization_id, athlete_profile_id, occurrence_id);

create table app.attendance_audit (
  id bigint generated always as identity primary key,
  organization_id uuid not null,
  occurrence_id uuid not null,
  athlete_profile_id uuid not null,
  previous_status text,
  status text not null,
  version bigint not null,
  changed_by_profile_id uuid not null references app.profiles(id) on delete restrict,
  changed_at timestamptz not null default now(),
  foreign key (organization_id, occurrence_id, athlete_profile_id)
    references app.attendance_records (organization_id, occurrence_id, athlete_profile_id) on delete restrict,
  unique (organization_id, occurrence_id, athlete_profile_id, version)
);

-- These predicates re-check the current subject and session in the database.
create function app.attendance_is_owner() returns boolean
language sql stable security definer set search_path = pg_catalog, app as $$
  select exists (
    select 1 from app.organization_memberships m
    join app.profiles p on p.id = m.profile_id
    join app.auth_sessions s on s.profile_id = p.id and s.organization_id = m.organization_id
    join app.organizations o on o.id = m.organization_id
    where m.organization_id = app.current_tenant_id() and m.role = 'owner'
      and m.status = 'active' and o.status = 'active'
      and p.auth_user_id = app.current_auth_subject_id()
      and s.session_id = app.current_auth_session_id()
      and s.assurance_level = 'aal2' and s.revoked_at is null
  )
$$;
create function app.attendance_is_self(target uuid) returns boolean
language sql stable security definer set search_path = pg_catalog, app as $$
  select exists (
    select 1 from app.organization_memberships m
    join app.profiles p on p.id = m.profile_id
    join app.auth_sessions s on s.profile_id = p.id and s.organization_id = m.organization_id
    join app.organizations o on o.id = m.organization_id
    where m.organization_id = app.current_tenant_id() and m.profile_id = target
      and m.role = 'athlete' and m.status = 'active' and o.status = 'active'
      and p.auth_user_id = app.current_auth_subject_id()
      and s.session_id = app.current_auth_session_id() and s.revoked_at is null
  )
$$;
revoke all on function app.attendance_is_owner(), app.attendance_is_self(uuid)
  from public, anon, authenticated, service_role;
grant execute on function app.attendance_is_owner(), app.attendance_is_self(uuid) to sysap_api;

alter table app.attendance_occurrences enable row level security;
alter table app.attendance_occurrences force row level security;
alter table app.attendance_records enable row level security;
alter table app.attendance_records force row level security;
alter table app.attendance_audit enable row level security;
alter table app.attendance_audit force row level security;
revoke all on app.attendance_occurrences, app.attendance_records, app.attendance_audit
  from public, anon, authenticated, service_role;
grant select, insert on app.attendance_occurrences to sysap_api;
grant select, insert, update on app.attendance_records to sysap_api;
grant select on app.attendance_audit to sysap_api;

create policy attendance_occurrences_read on app.attendance_occurrences for select to sysap_api
  using (organization_id = app.current_tenant_id() and
    (app.attendance_is_owner() or exists (
      select 1 from app.attendance_records r where r.organization_id = attendance_occurrences.organization_id
        and r.occurrence_id = attendance_occurrences.id and app.attendance_is_self(r.athlete_profile_id)
    )));
create policy attendance_occurrences_insert on app.attendance_occurrences for insert to sysap_api
  with check (organization_id = app.current_tenant_id() and app.attendance_is_owner());
create policy attendance_records_read on app.attendance_records for select to sysap_api
  using (organization_id = app.current_tenant_id() and
    (app.attendance_is_owner() or app.attendance_is_self(athlete_profile_id)));
create policy attendance_records_insert on app.attendance_records for insert to sysap_api
  with check (organization_id = app.current_tenant_id() and app.attendance_is_owner());
create policy attendance_records_update on app.attendance_records for update to sysap_api
  using (organization_id = app.current_tenant_id() and app.attendance_is_owner())
  with check (organization_id = app.current_tenant_id() and app.attendance_is_owner());
create policy attendance_audit_owner_read on app.attendance_audit for select to sysap_api
  using (organization_id = app.current_tenant_id() and app.attendance_is_owner());

create function app.attendance_check_occurrence() returns trigger
language plpgsql security definer set search_path = pg_catalog, app as $$
begin
  if new.organization_id is distinct from app.current_tenant_id() or not app.attendance_is_owner() then
    raise exception using errcode = '42501', message = 'access denied';
  end if;
  perform 1 from app.training_groups where organization_id = new.organization_id and id = new.training_group_id for update;
  if not found then raise exception using errcode = '23503', message = 'training group not found'; end if;
  if new.extraordinary_session_id is not null and not exists (
    select 1 from app.training_sessions s where s.id = new.extraordinary_session_id
      and s.organization_id = new.organization_id and s.training_group_id = new.training_group_id
      and s.session_date = new.session_date and s.is_extraordinary and s.status <> 'cancelled'
  ) then
    raise exception using errcode = '23503', message = 'training session not found';
  end if;
  return new;
end;
$$;
revoke all on function app.attendance_check_occurrence() from public, anon, authenticated, service_role, sysap_api;
create trigger attendance_validate_occurrence before insert on app.attendance_occurrences
  for each row execute function app.attendance_check_occurrence();

-- A missing record is returned as NULL, never manufactured as an absence.
-- This projection uses only proven intervals and is available to owners only.
create function app.attendance_roster(target_occurrence uuid)
returns table(athlete_profile_id uuid, display_name text, status text, version bigint)
language plpgsql stable security definer set search_path = pg_catalog, app as $$
begin
  if not app.attendance_is_owner() then
    raise exception using errcode = '42501', message = 'access denied';
  end if;
  return query
    select ap.id, ap.display_name, r.status, r.version
    from app.attendance_occurrences o
    join app.athlete_profiles ap on ap.organization_id = o.organization_id
    join app.organization_memberships m on m.organization_id = ap.organization_id and m.profile_id = ap.id and m.role = 'athlete'
    left join app.attendance_records r on r.organization_id = o.organization_id and r.occurrence_id = o.id and r.athlete_profile_id = ap.id
    where o.organization_id = app.current_tenant_id() and o.id = target_occurrence
      and m.created_at <= o.original_starts_at
      and ((m.closed_at is not null and m.closed_at > o.original_starts_at) or (m.closed_at is null and m.status = 'active'))
      and exists (select 1 from app.training_group_athletes ga
        where ga.organization_id = o.organization_id and ga.training_group_id = o.training_group_id and ga.athlete_profile_id = ap.id
          and ga.created_at <= o.original_starts_at and (ga.ended_at is null or ga.ended_at > o.original_starts_at))
    order by ap.id;
end;
$$;
revoke all on function app.attendance_roster(uuid) from public, anon, authenticated, service_role;
grant execute on function app.attendance_roster(uuid) to sysap_api;

-- Check eligibility even if a future API caller bypasses the current handler.
-- A locked membership serializes this check with athlete archival.
create function app.attendance_check_record() returns trigger
language plpgsql security definer set search_path = pg_catalog, app as $$
declare occ app.attendance_occurrences%rowtype;
begin
  select * into occ from app.attendance_occurrences
   where organization_id = new.organization_id and id = new.occurrence_id;
  if not found or new.organization_id is distinct from app.current_tenant_id() then
    raise exception using errcode = '42501', message = 'access denied';
  end if;
  perform 1 from app.training_groups where organization_id = occ.organization_id and id = occ.training_group_id for update;
  if occ.original_starts_at > statement_timestamp() then
    raise exception using errcode = 'P0001', message = 'attendance_future_session';
  end if;
  if exists (
    select 1 from app.training_sessions s
    where s.organization_id = occ.organization_id and s.training_group_id = occ.training_group_id
      and s.status = 'cancelled'
      and ((occ.extraordinary_session_id is not null and s.id = occ.extraordinary_session_id)
        or (occ.extraordinary_session_id is null and not s.is_extraordinary and s.session_date = occ.session_date))
  ) then
    raise exception using errcode = 'P0001', message = 'attendance_cancelled_session';
  end if;
  perform 1 from app.organization_memberships m
   where m.organization_id = new.organization_id and m.profile_id = new.athlete_profile_id and m.role = 'athlete' for update;
  if not exists (
    select 1 from app.training_group_athletes ga
    join app.athlete_profiles ap on ap.id = ga.athlete_profile_id and ap.organization_id = ga.organization_id
    join app.organization_memberships m on m.organization_id = ga.organization_id and m.profile_id = ga.athlete_profile_id and m.role = 'athlete'
    where ga.organization_id = new.organization_id and ga.training_group_id = occ.training_group_id
      and ga.athlete_profile_id = new.athlete_profile_id
      and ga.created_at <= occ.original_starts_at and (ga.ended_at is null or ga.ended_at > occ.original_starts_at)
      and m.created_at <= occ.original_starts_at
      and ((m.closed_at is not null and m.closed_at > occ.original_starts_at)
        or (m.closed_at is null and m.status = 'active'))
  ) then
    raise exception using errcode = 'P0001', message = 'attendance_not_eligible';
  end if;
  return new;
end;
$$;
revoke all on function app.attendance_check_record() from public, anon, authenticated, service_role, sysap_api;
create trigger attendance_validate before insert or update on app.attendance_records
  for each row execute function app.attendance_check_record();

create function app.attendance_audit_change() returns trigger
language plpgsql security definer set search_path = pg_catalog, app as $$
declare actor_id uuid;
begin
  select p.id into actor_id from app.profiles p where p.auth_user_id = app.current_auth_subject_id();
  if not app.attendance_is_owner() or new.updated_by_profile_id is distinct from actor_id then
    raise exception using errcode = '42501', message = 'access denied';
  end if;
  if tg_op = 'INSERT' then
    if new.version <> 1 then raise exception 'invalid attendance version'; end if;
    insert into app.attendance_audit (organization_id, occurrence_id, athlete_profile_id, previous_status, status, version, changed_by_profile_id)
      values (new.organization_id, new.occurrence_id, new.athlete_profile_id, null, new.status, new.version, actor_id);
  else
    if (new.organization_id, new.occurrence_id, new.athlete_profile_id) is distinct from
       (old.organization_id, old.occurrence_id, old.athlete_profile_id) or new.version <> old.version + 1 then
      raise exception 'invalid attendance version or identity';
    end if;
    insert into app.attendance_audit (organization_id, occurrence_id, athlete_profile_id, previous_status, status, version, changed_by_profile_id)
      values (new.organization_id, new.occurrence_id, new.athlete_profile_id, old.status, new.status, new.version, actor_id);
  end if;
  return new;
end;
$$;
revoke all on function app.attendance_audit_change() from public, anon, authenticated, service_role, sysap_api;
create trigger attendance_audit_after_change after insert or update on app.attendance_records
  for each row execute function app.attendance_audit_change();

-- The group row is the common serialization point for a new record and both
-- recurring overrides and extraordinary mutations. The Go write path must lock
-- it before resolving the occurrence and inserting any attendance record.
create function app.guard_attendance_session_change() returns trigger
language plpgsql security definer set search_path = pg_catalog, app as $$
begin
  perform 1 from app.training_groups g
    where g.organization_id = new.organization_id and g.id = new.training_group_id for update;
  if exists (
    select 1 from app.attendance_occurrences o
    where o.organization_id = new.organization_id and
      ((new.is_extraordinary and o.extraordinary_session_id = new.id) or
       (not new.is_extraordinary and o.extraordinary_session_id is null
        and o.training_group_id = new.training_group_id and o.session_date = new.session_date))
  ) then
    raise exception using errcode = 'P0001', message = 'attendance_history_locked';
  end if;
  return new;
end;
$$;
revoke all on function app.guard_attendance_session_change() from public, anon, authenticated, service_role, sysap_api;
create trigger attendance_guard_session before insert or update on app.training_sessions
  for each row execute function app.guard_attendance_session_change();

-- Replacing the weekly routine must not silently move a future occurrence
-- with recorded attendance. Routine edits currently delete and reinsert rows,
-- so edits touching such a weekday are conservatively rejected.
create function app.guard_attendance_schedule_change() returns trigger
language plpgsql security definer set search_path = pg_catalog, app as $$
declare target_org uuid; target_group uuid; target_weekday smallint;
begin
  if tg_op = 'DELETE' then
    target_org := old.organization_id; target_group := old.training_group_id; target_weekday := old.weekday;
  else
    target_org := new.organization_id; target_group := new.training_group_id; target_weekday := new.weekday;
  end if;
  perform 1 from app.training_groups where organization_id = target_org and id = target_group for update;
  if exists (
    select 1 from app.attendance_occurrences o
    where o.organization_id = target_org and o.training_group_id = target_group
      and o.extraordinary_session_id is null and o.original_starts_at >= now()
      and extract(dow from o.session_date) = target_weekday
  ) then
    raise exception using errcode = 'P0001', message = 'attendance_history_locked';
  end if;
  if tg_op = 'DELETE' then return old; end if;
  return new;
end;
$$;
revoke all on function app.guard_attendance_schedule_change() from public, anon, authenticated, service_role, sysap_api;
create trigger attendance_guard_schedule before insert or update or delete on app.training_group_schedules
  for each row execute function app.guard_attendance_schedule_change();

commit;
