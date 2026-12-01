-- Align the database guardian requirement with the API's civil-date rule.
-- Rollback: restore app.enforce_minor_guardian_link() from
-- 20261115115441_guardian_minor_link_serialization.sql. Reverting can weaken
-- guardian requirements for athletes near their fifteenth birthday.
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

  -- Keep the athlete row as a serialization point for concurrent link changes.
  select a.birth_date into athlete_birth_date
  from app.athlete_profiles a
  where a.organization_id = athlete_org and a.id = athlete_id
  for update;

  if athlete_birth_date is not null
     and athlete_birth_date > (local_today - interval '15 years')::date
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
