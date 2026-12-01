-- No database migration was applied as part of this delivery.
-- Rollback after use requires preserving/exporting all evaluation history.
-- Then drop evaluation_guard_session from app.training_sessions, drop the
-- evaluation tables (and their policies/triggers), and drop the functions.
begin;

create table app.evaluation_occurrences (
  id uuid primary key default gen_random_uuid(),
  organization_id uuid not null,
  training_group_id uuid not null,
  session_date date not null,
  extraordinary_session_id uuid references app.training_sessions(id) on delete restrict,
  original_starts_at timestamptz not null,
  unique (organization_id, id),
  foreign key (organization_id, training_group_id)
    references app.training_groups(organization_id, id) on delete restrict
);
create unique index evaluation_occurrences_recurring_unique
  on app.evaluation_occurrences (organization_id, training_group_id, session_date)
  where extraordinary_session_id is null;
create unique index evaluation_occurrences_extraordinary_unique
  on app.evaluation_occurrences (organization_id, extraordinary_session_id)
  where extraordinary_session_id is not null;

create table app.evaluations (
  id uuid primary key default gen_random_uuid(),
  organization_id uuid not null,
  occurrence_id uuid not null,
  athlete_profile_id uuid not null references app.athlete_profiles(id) on delete restrict,
  version bigint not null default 1 check (version > 0),
  unique (organization_id, id),
  unique (organization_id, occurrence_id, athlete_profile_id),
  foreign key (organization_id, occurrence_id)
    references app.evaluation_occurrences(organization_id, id) on delete restrict
);
create index evaluations_athlete_idx on app.evaluations (organization_id, athlete_profile_id, id);

create function app.evaluation_grades_valid(grades smallint[]) returns boolean
language sql immutable strict set search_path = pg_catalog as $$
  select array_ndims(grades) = 1 and array_lower(grades, 1) = 1 and cardinality(grades) = 10
    and not exists (select 1 from unnest(grades) grade where grade < 0 or grade > 100)
$$;

create table app.evaluation_revisions (
  organization_id uuid not null,
  evaluation_id uuid not null,
  version bigint not null check (version > 0),
  grades_tenths smallint[] not null check (app.evaluation_grades_valid(grades_tenths)),
  feedback text not null,
  changed_by_profile_id uuid not null references app.profiles(id) on delete restrict,
  changed_at timestamptz not null default now(),
  primary key (organization_id, evaluation_id, version),
  foreign key (organization_id, evaluation_id)
    references app.evaluations(organization_id, id) on delete restrict
);

alter table app.evaluation_occurrences enable row level security;
alter table app.evaluation_occurrences force row level security;
alter table app.evaluations enable row level security;
alter table app.evaluations force row level security;
alter table app.evaluation_revisions enable row level security;
alter table app.evaluation_revisions force row level security;

-- Access checks the active organization, membership and non-revoked session.
revoke all on app.evaluation_occurrences, app.evaluations, app.evaluation_revisions
  from public, anon, authenticated, service_role, sysap_api;
revoke all on function app.evaluation_grades_valid(smallint[])
  from public, anon, authenticated, service_role, sysap_api;

create function app.evaluation_is_owner() returns boolean
language sql stable security definer set search_path = pg_catalog, app as $$
  select exists (
    select 1 from app.organization_memberships m
    join app.profiles p on p.id = m.profile_id
    join app.auth_sessions s on s.profile_id = p.id and s.organization_id = m.organization_id
    join app.organizations o on o.id = m.organization_id
    where m.organization_id = app.current_tenant_id() and m.role = 'owner'
      and m.status = 'active' and o.status = 'active'
      and p.auth_user_id = app.current_auth_subject_id() and p.suspended_at is null
      and s.session_id = app.current_auth_session_id()
      and s.assurance_level = 'aal2' and s.revoked_at is null
      and exists (select 1 from app.mfa_factors f where f.profile_id = p.id and f.status = 'verified')
  )
$$;
create function app.evaluation_is_self(target uuid) returns boolean
language sql stable security definer set search_path = pg_catalog, app as $$
  select exists (
    select 1 from app.organization_memberships m
    join app.profiles p on p.id = m.profile_id
    join app.auth_sessions s on s.profile_id = p.id and s.organization_id = m.organization_id
    join app.organizations o on o.id = m.organization_id
    where m.organization_id = app.current_tenant_id() and m.profile_id = target
      and m.role = 'athlete' and m.status = 'active' and o.status = 'active'
      and p.auth_user_id = app.current_auth_subject_id() and p.suspended_at is null
      and s.session_id = app.current_auth_session_id() and s.revoked_at is null
  )
$$;
revoke all on function app.evaluation_is_owner(), app.evaluation_is_self(uuid)
  from public, anon, authenticated, service_role;
grant execute on function app.evaluation_is_owner(), app.evaluation_is_self(uuid) to sysap_api;
grant select on app.evaluation_occurrences, app.evaluations, app.evaluation_revisions to sysap_api;
grant insert on app.evaluation_occurrences, app.evaluations, app.evaluation_revisions to sysap_api;
grant update (version) on app.evaluations to sysap_api;
grant execute on function app.evaluation_grades_valid(smallint[]) to sysap_api;

create policy evaluations_read on app.evaluations for select to sysap_api
  using (organization_id = app.current_tenant_id()
    and (app.evaluation_is_owner() or app.evaluation_is_self(athlete_profile_id)));
create policy evaluation_occurrences_read on app.evaluation_occurrences for select to sysap_api
  using (organization_id = app.current_tenant_id() and
    (app.evaluation_is_owner() or exists (
      select 1 from app.evaluations e where e.organization_id = evaluation_occurrences.organization_id
        and e.occurrence_id = evaluation_occurrences.id and app.evaluation_is_self(e.athlete_profile_id)
    )));
create policy evaluation_revisions_read on app.evaluation_revisions for select to sysap_api
  using (organization_id = app.current_tenant_id() and
    (app.evaluation_is_owner() or exists (
      select 1 from app.evaluations e where e.organization_id = evaluation_revisions.organization_id
        and e.id = evaluation_revisions.evaluation_id and app.evaluation_is_self(e.athlete_profile_id)
    )));

create policy evaluation_occurrences_insert on app.evaluation_occurrences for insert to sysap_api
  with check (organization_id = app.current_tenant_id() and app.evaluation_is_owner());
create policy evaluations_insert on app.evaluations for insert to sysap_api
  with check (organization_id = app.current_tenant_id() and app.evaluation_is_owner());
create policy evaluations_update on app.evaluations for update to sysap_api
  using (organization_id = app.current_tenant_id() and app.evaluation_is_owner())
  with check (organization_id = app.current_tenant_id() and app.evaluation_is_owner());
create policy evaluation_revisions_insert on app.evaluation_revisions for insert to sysap_api
  with check (organization_id = app.current_tenant_id() and app.evaluation_is_owner()
    and exists (select 1 from app.profiles p where p.id = changed_by_profile_id
      and p.auth_user_id = app.current_auth_subject_id()));

-- The owner cannot normally see another athlete's membership under RLS. This
-- narrow predicate checks and locks the historical evidence without exposing it.
create function app.evaluation_eligible(target_group uuid, target_athlete uuid, target_start timestamptz)
returns boolean language plpgsql security definer set search_path = pg_catalog, app as $$
begin
  if not app.evaluation_is_owner() or target_start is null or target_start > now() then
    return false;
  end if;
  perform 1 from app.organization_memberships m
    where m.organization_id = app.current_tenant_id() and m.profile_id = target_athlete
      and m.role = 'athlete' for update;
  if not found then return false; end if;
  perform 1 from app.training_group_athletes ga
    where ga.organization_id = app.current_tenant_id() and ga.training_group_id = target_group
      and ga.athlete_profile_id = target_athlete
      and ga.created_at <= target_start and (ga.ended_at is null or ga.ended_at > target_start)
    for update;
  if not found then return false; end if;
  return exists (
    select 1 from app.organization_memberships m
    join app.athlete_profiles a on a.organization_id = m.organization_id and a.id = m.profile_id
    where m.organization_id = app.current_tenant_id() and m.profile_id = target_athlete
      and m.role = 'athlete' and m.created_at <= target_start
      and ((m.closed_at is not null and m.closed_at >= m.created_at and m.closed_at > target_start)
        or (m.closed_at is null and m.status = 'active'))
  );
end;
$$;
revoke all on function app.evaluation_eligible(uuid, uuid, timestamptz)
  from public, anon, authenticated, service_role;
grant execute on function app.evaluation_eligible(uuid, uuid, timestamptz) to sysap_api;

-- Recurring schedules are resolved by the API while holding this same lock.
-- The trigger additionally ties extraordinary IDs to their tenant and group.
create function app.evaluation_check_occurrence() returns trigger
language plpgsql security definer set search_path = pg_catalog, app as $$
begin
  if not app.evaluation_is_owner() or new.organization_id is distinct from app.current_tenant_id() then
    raise exception using errcode = '42501', message = 'access denied';
  end if;
  perform 1 from app.training_groups where organization_id = new.organization_id and id = new.training_group_id for update;
  if not found or new.original_starts_at > now()
    or (new.original_starts_at at time zone 'America/Fortaleza')::date <> new.session_date then
    raise exception using errcode = '23514', message = 'invalid evaluation occurrence';
  end if;
  if new.extraordinary_session_id is not null and not exists (
    select 1 from app.training_sessions s where s.id = new.extraordinary_session_id
      and s.organization_id = new.organization_id and s.training_group_id = new.training_group_id
      and s.session_date = new.session_date and s.is_extraordinary and s.status = 'confirmed'
      and s.created_at = s.updated_at and s.created_at <= new.original_starts_at
      and (s.session_date + s.starts_at) at time zone 'America/Fortaleza' = new.original_starts_at
  ) then
    raise exception using errcode = '23514', message = 'invalid evaluation occurrence';
  end if;
  return new;
end;
$$;
revoke all on function app.evaluation_check_occurrence() from public, anon, authenticated, service_role, sysap_api;
create trigger evaluation_validate_occurrence before insert on app.evaluation_occurrences
  for each row execute function app.evaluation_check_occurrence();

create function app.evaluation_check_record() returns trigger
language plpgsql security definer set search_path = pg_catalog, app as $$
declare occ app.evaluation_occurrences%rowtype;
begin
  if not app.evaluation_is_owner() or new.organization_id is distinct from app.current_tenant_id() then
    raise exception using errcode = '42501', message = 'access denied';
  end if;
  if tg_op = 'UPDATE' then
    if (new.organization_id, new.id, new.occurrence_id, new.athlete_profile_id) is distinct from
       (old.organization_id, old.id, old.occurrence_id, old.athlete_profile_id) or new.version <> old.version + 1 then
      raise exception using errcode = '23514', message = 'invalid evaluation identity or version';
    end if;
    return new;
  end if;
  if new.version <> 1 then raise exception using errcode = '23514', message = 'invalid evaluation version'; end if;
  select * into occ from app.evaluation_occurrences where organization_id = new.organization_id and id = new.occurrence_id;
  if not found then raise exception using errcode = '23503', message = 'occurrence not found'; end if;
  perform 1 from app.training_groups where organization_id = occ.organization_id and id = occ.training_group_id for update;
  if not app.evaluation_eligible(occ.training_group_id, new.athlete_profile_id, occ.original_starts_at) then
    raise exception using errcode = 'P0001', message = 'evaluation_not_eligible';
  end if;
  return new;
end;
$$;
revoke all on function app.evaluation_check_record() from public, anon, authenticated, service_role, sysap_api;
create trigger evaluation_validate_record before insert or update on app.evaluations
  for each row execute function app.evaluation_check_record();

create function app.evaluation_check_revision() returns trigger
language plpgsql security definer set search_path = pg_catalog, app as $$
begin
  if not app.evaluation_is_owner() or new.organization_id is distinct from app.current_tenant_id()
    or not exists (select 1 from app.profiles p where p.id = new.changed_by_profile_id
      and p.auth_user_id = app.current_auth_subject_id()) then
    raise exception using errcode = '42501', message = 'access denied';
  end if;
  if not exists (select 1 from app.evaluations e where e.organization_id = new.organization_id
    and e.id = new.evaluation_id and e.version = new.version) then
    raise exception using errcode = '23514', message = 'invalid evaluation revision';
  end if;
  return new;
end;
$$;
revoke all on function app.evaluation_check_revision() from public, anon, authenticated, service_role, sysap_api;
create trigger evaluation_validate_revision before insert on app.evaluation_revisions
  for each row execute function app.evaluation_check_revision();

-- Both mutations and evaluation creation serialize on the group. Once an
-- evaluation exists, a session's old or new identity cannot be changed.
create function app.guard_evaluation_session_change() returns trigger
language plpgsql security definer set search_path = pg_catalog, app as $$
begin
  if tg_op = 'UPDATE' and (old.organization_id, old.training_group_id) is distinct from
      (new.organization_id, new.training_group_id) then
    -- Cross-group moves are conservatively forbidden when the old identity is evaluated.
    perform 1 from app.training_groups g where
      (g.organization_id = old.organization_id and g.id = old.training_group_id) or
      (g.organization_id = new.organization_id and g.id = new.training_group_id)
      order by g.organization_id, g.id for update;
  elsif tg_op = 'DELETE' then
    perform 1 from app.training_groups g where g.organization_id = old.organization_id and g.id = old.training_group_id for update;
  else
    perform 1 from app.training_groups g where g.organization_id = new.organization_id and g.id = new.training_group_id for update;
  end if;
  if tg_op <> 'INSERT' then
    if exists (select 1 from app.evaluation_occurrences o join app.evaluations e
      on e.organization_id = o.organization_id and e.occurrence_id = o.id
      where o.organization_id = old.organization_id and
       ((old.is_extraordinary and o.extraordinary_session_id = old.id) or
        (not old.is_extraordinary and o.extraordinary_session_id is null
         and o.training_group_id = old.training_group_id and o.session_date = old.session_date))) then
      raise exception using errcode = 'P0001', message = 'evaluation_history_locked';
    end if;
  end if;
  if tg_op <> 'DELETE' then
    if exists (select 1 from app.evaluation_occurrences o join app.evaluations e
      on e.organization_id = o.organization_id and e.occurrence_id = o.id
      where o.organization_id = new.organization_id and
       ((new.is_extraordinary and o.extraordinary_session_id = new.id) or
        (not new.is_extraordinary and o.extraordinary_session_id is null
         and o.training_group_id = new.training_group_id and o.session_date = new.session_date))) then
      raise exception using errcode = 'P0001', message = 'evaluation_history_locked';
    end if;
  end if;
  if tg_op = 'DELETE' then return old; end if;
  return new;
end;
$$;
revoke all on function app.guard_evaluation_session_change() from public, anon, authenticated, service_role, sysap_api;
create trigger evaluation_guard_session before insert or update or delete on app.training_sessions
  for each row execute function app.guard_evaluation_session_change();

commit;
