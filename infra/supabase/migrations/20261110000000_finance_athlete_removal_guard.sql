-- Financial records block athlete removal until product defines termination.
-- Rollback: drop these triggers and functions; this removes the protection but
-- does not delete or rewrite financial records.
begin;

-- Serialize initial settings creation with archival/deletion. This function is
-- a trigger, not a public API; the existing finance RLS authorizes writes.
create function app.finance_require_active_athlete() returns trigger
language plpgsql security definer set search_path = pg_catalog, app as $$
declare athlete_state text;
begin
  select status into athlete_state from app.athlete_profiles
    where id = new.athlete_profile_id and organization_id = new.organization_id
    for update;
  if not found or athlete_state <> 'activated' or not exists (
    select 1 from app.organization_memberships
    where organization_id = new.organization_id and profile_id = new.athlete_profile_id
      and role = 'athlete' and status = 'active'
  ) then
    raise exception using errcode = '23514', message = 'finance requires an active athlete';
  end if;
  return new;
end $$;
revoke all on function app.finance_require_active_athlete() from public, anon, authenticated, service_role, sysap_api;
create trigger finance_settings_active_athlete
  before insert or update on app.finance_settings
  for each row execute function app.finance_require_active_athlete();

-- The target athlete row is already locked by UPDATE/DELETE. This lock is also
-- acquired by settings writes above, so either operation sees the other's commit.
create function app.finance_block_athlete_removal() returns trigger
language plpgsql security definer set search_path = pg_catalog, app as $$
begin
  if tg_op = 'DELETE' then
    if exists (select 1 from app.finance_settings f where f.organization_id = old.organization_id and f.athlete_profile_id = old.id) then
      raise exception using errcode = '23514', message = 'athlete with financial records cannot be removed';
    end if;
    return old;
  end if;
  if new.status = 'archived' and old.status is distinct from new.status
     and exists (select 1 from app.finance_settings f where f.organization_id = old.organization_id and f.athlete_profile_id = old.id) then
    raise exception using errcode = '23514', message = 'athlete with financial records cannot be removed';
  end if;
  return new;
end $$;
revoke all on function app.finance_block_athlete_removal() from public, anon, authenticated, service_role, sysap_api;
create trigger finance_athlete_removal_guard
  before update of status or delete on app.athlete_profiles
  for each row execute function app.finance_block_athlete_removal();

commit;
