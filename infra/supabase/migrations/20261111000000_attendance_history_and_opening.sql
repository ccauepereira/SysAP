-- Preserve recorded decisions in the owner roster and prevent new future
-- snapshots. Rollback: restore attendance_roster and
-- attendance_check_occurrence from 20261109000000/20261107000000 respectively;
-- this reintroduces the historical visibility and future-lock limitations.
begin;

create or replace function app.attendance_roster(target_occurrence uuid)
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
    left join app.organization_memberships m on m.organization_id = ap.organization_id and m.profile_id = ap.id and m.role = 'athlete'
    left join app.attendance_records r on r.organization_id = o.organization_id and r.occurrence_id = o.id and r.athlete_profile_id = ap.id
    where o.organization_id = app.current_tenant_id() and o.id = target_occurrence
      and (r.athlete_profile_id is not null or (
        m.created_at <= o.original_starts_at
        and ((m.closed_at is not null and m.closed_at > o.original_starts_at) or (m.closed_at is null and m.status = 'active'))
        and exists (select 1 from app.training_group_athletes ga
          where ga.organization_id = o.organization_id and ga.training_group_id = o.training_group_id and ga.athlete_profile_id = ap.id
            and ga.created_at <= o.original_starts_at and (ga.ended_at is null or ga.ended_at > o.original_starts_at))
      ))
    order by ap.id;
end;
$$;

create or replace function app.attendance_check_occurrence() returns trigger
language plpgsql security definer set search_path = pg_catalog, app as $$
begin
  if new.organization_id is distinct from app.current_tenant_id() or not app.attendance_is_owner() then
    raise exception using errcode = '42501', message = 'access denied';
  end if;
  if new.original_starts_at > statement_timestamp() then
    raise exception using errcode = 'P0001', message = 'attendance_future_session';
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

commit;
