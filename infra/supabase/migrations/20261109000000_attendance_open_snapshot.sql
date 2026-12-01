-- Upgrade databases which applied attendance before empty-call opening.
-- Rollback requires restoring the earlier three-column roster function and
-- guards that check for records; doing so is incompatible with the new API.
begin;

drop function app.attendance_roster(uuid);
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

create or replace function app.guard_attendance_session_change() returns trigger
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

create or replace function app.guard_attendance_schedule_change() returns trigger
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

commit;
