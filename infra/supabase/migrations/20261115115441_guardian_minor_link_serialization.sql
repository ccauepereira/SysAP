-- Serialize changes to guardian links and birth dates on the athlete row so
-- concurrent transactions cannot each observe a different active guardian
-- and commit a minor with no active links.
-- Rollback: restore app.enforce_minor_guardian_link() from
-- 20261114090000_guardian_accounts_and_links.sql. Reverting is unsafe if
-- active guardian links have since been changed concurrently.
begin;

create or replace function app.enforce_minor_guardian_link()
returns trigger
language plpgsql
set search_path = ''
as $$
declare
  athlete_org uuid;
  athlete_id uuid;
  athlete_birth_date date;
  local_today date := pg_catalog.timezone('America/Fortaleza', pg_catalog.now())::date;
begin
  if tg_table_name = 'athlete_profiles' then
    athlete_org := new.organization_id;
    athlete_id := new.id;
  else
    athlete_org := new.organization_id;
    athlete_id := new.athlete_profile_id;
  end if;

  -- This row is the serialization point shared by all deferred checks for the
  -- athlete. The separate existence query below runs after any lock wait and
  -- therefore sees a concurrent transaction's committed link closure.
  select a.birth_date into athlete_birth_date
  from app.athlete_profiles a
  where a.organization_id = athlete_org and a.id = athlete_id
  for update;

  if athlete_birth_date is not null
     and pg_catalog.age(local_today::timestamp, athlete_birth_date::timestamp) < interval '15 years'
     and not exists (
       select 1 from app.guardian_athlete_links l
       where l.organization_id = athlete_org
         and l.athlete_profile_id = athlete_id
         and l.status = 'active'
     ) then
    raise exception using errcode = '23514', constraint = 'athlete_minor_guardian_required',
      message = 'athlete under 15 requires an authorized guardian link';
  end if;
  return null;
end;
$$;

commit;
