begin;

-- Removing an athlete is deliberately conservative. A never-activated profile
-- with no references may be deleted; otherwise the account is archived and
-- its organization sessions are revoked while its identity/history remain.
-- Rollback: dropping this function restores the prior API behavior. Any
-- archive/session-revocation effects are intentionally not auto-reversed; they
-- require a separately reviewed compensating operation to avoid restoring
-- access or erasing the audit trail by accident.
create or replace function app.remove_athlete_safely(
  target_organization_id uuid,
  target_athlete_profile_id uuid
)
returns table(action text, reason text)
language plpgsql
volatile
security definer
set search_path = pg_catalog, app
as $$
declare
  athlete_status text;
  profile_auth_user_id uuid;
  membership_id uuid;
  has_group_links boolean;
  has_activation_activity boolean;
  has_matching_auth_identity boolean;
  has_profile_references boolean := false;
  fk record;
  join_predicate text;
  membership_exclusion text;
  reference_exists boolean;
begin
  if target_organization_id is distinct from app.current_tenant_id()
     or not exists (
       select 1
       from app.organization_memberships m
       join app.profiles p on p.id = m.profile_id
       join app.auth_sessions s on s.profile_id = p.id
       where m.organization_id = target_organization_id
         and m.role = 'owner'
         and m.status = 'active'
         and p.auth_user_id = app.current_auth_subject_id()
         and s.session_id = app.current_auth_session_id()
         and s.organization_id = target_organization_id
         and s.assurance_level = 'aal2'
         and s.revoked_at is null
     ) then
    raise exception using errcode = '42501', message = 'access denied';
  end if;

  select ap.status, p.auth_user_id, m.id
    into athlete_status, profile_auth_user_id, membership_id
  from app.athlete_profiles ap
  join app.profiles p on p.id = ap.id
  join app.organization_memberships m
    on m.profile_id = ap.id
   and m.organization_id = ap.organization_id
   and m.role = 'athlete'
  where ap.id = target_athlete_profile_id
    and ap.organization_id = target_organization_id
  for update of ap, p, m;

  if not found then
    raise exception using errcode = 'P0002', message = 'athlete not found';
  end if;

  -- Activation creates the GoTrue identity before committing the profile link.
  -- If a prior partial attempt left an unlinked identity, a matching contact
  -- is enough to preserve the pending record instead of deleting its trace.
  select exists (
    select 1
    from app.athlete_profiles ap
    join auth.users u on
      (nullif(trim(ap.email), '') is not null and lower(u.email) = lower(trim(ap.email)))
      or (nullif(trim(ap.phone_e164), '') is not null and u.phone = trim(ap.phone_e164))
    where ap.id = target_athlete_profile_id
  ) into has_matching_auth_identity;

  select exists (
    select 1 from app.training_group_athletes ga
    where ga.organization_id = target_organization_id
      and ga.athlete_profile_id = target_athlete_profile_id
  ) or exists (
    select 1 from app.athlete_training_notices n
    where n.organization_id = target_organization_id
      and n.athlete_profile_id = target_athlete_profile_id
  ) into has_group_links;

  select exists (
    select 1 from app.activation_challenges c
    where c.athlete_profile_id = target_athlete_profile_id
  ) or exists (
    select 1 from app.activation_proofs p
    where p.athlete_profile_id = target_athlete_profile_id
  ) or exists (
    select 1 from app.activation_invitations i
    where i.profile_id = target_athlete_profile_id
      and (i.delivery_attempt_count > 0 or i.status <> 'pending')
  ) into has_activation_activity;

  -- Discover profile foreign keys instead of maintaining an incomplete list
  -- of audit, login, recovery, MFA and future operational references.
  for fk in
    select c.conrelid, c.conkey, c.confkey
    from pg_constraint c
    where c.contype = 'f'
      and c.confrelid = 'app.profiles'::regclass
  loop
    if fk.conrelid = 'app.organization_memberships'::regclass then
      continue;
    end if;
    select string_agg(format('child.%I = parent.%I', ca.attname, pa.attname), ' and ')
      into join_predicate
    from unnest(fk.conkey) with ordinality child_key(attnum, ord)
    join unnest(fk.confkey) with ordinality parent_key(attnum, ord) using (ord)
    join pg_attribute ca on ca.attrelid = fk.conrelid and ca.attnum = child_key.attnum
    join pg_attribute pa on pa.attrelid = 'app.profiles'::regclass and pa.attnum = parent_key.attnum;
    execute format(
      'select exists(select 1 from %s child join app.profiles parent on %s where parent.id = $1)',
      fk.conrelid::regclass, join_predicate
    ) into reference_exists using target_athlete_profile_id;
    has_profile_references := has_profile_references or reference_exists;
  end loop;

  -- A new table referencing an athlete is treated as preserved history unless
  -- it is the invitation row explicitly removed by the safe-delete path.
  for fk in
    select c.conrelid, c.conkey, c.confkey
    from pg_constraint c
    where c.contype = 'f'
      and c.confrelid = 'app.athlete_profiles'::regclass
      and c.conrelid <> 'app.activation_invitations'::regclass
  loop
    select string_agg(format('child.%I = parent.%I', ca.attname, pa.attname), ' and ')
      into join_predicate
    from unnest(fk.conkey) with ordinality child_key(attnum, ord)
    join unnest(fk.confkey) with ordinality parent_key(attnum, ord) using (ord)
    join pg_attribute ca on ca.attrelid = fk.conrelid and ca.attnum = child_key.attnum
    join pg_attribute pa on pa.attrelid = 'app.athlete_profiles'::regclass and pa.attnum = parent_key.attnum;
    execute format(
      'select exists(select 1 from %s child join app.athlete_profiles parent on %s where parent.id = $1)',
      fk.conrelid::regclass, join_predicate
    ) into reference_exists using target_athlete_profile_id;
    has_group_links := has_group_links or reference_exists;
  end loop;

  -- Also preserve a membership if any record names it as creator/assignee or
  -- another relationship; only the membership row itself is removable.
  for fk in
    select c.conrelid, c.conkey, c.confkey
    from pg_constraint c
    where c.contype = 'f'
      and c.confrelid = 'app.organization_memberships'::regclass
  loop
    if fk.conrelid = 'app.organization_memberships'::regclass then
      membership_exclusion := 'child.id is distinct from $2';
    else
      membership_exclusion := 'true';
    end if;
    select string_agg(format('child.%I = parent.%I', ca.attname, pa.attname), ' and ')
      into join_predicate
    from unnest(fk.conkey) with ordinality child_key(attnum, ord)
    join unnest(fk.confkey) with ordinality parent_key(attnum, ord) using (ord)
    join pg_attribute ca on ca.attrelid = fk.conrelid and ca.attnum = child_key.attnum
    join pg_attribute pa on pa.attrelid = 'app.organization_memberships'::regclass and pa.attnum = parent_key.attnum;
    execute format(
      'select exists(select 1 from %s child join app.organization_memberships parent on %s where parent.id = $1 and %s)',
      fk.conrelid::regclass, join_predicate, membership_exclusion
    ) into reference_exists using membership_id, membership_id;
    has_profile_references := has_profile_references or reference_exists;
  end loop;

  -- A profile with another organization membership is global identity state;
  -- it must never be physically deleted by this tenant-scoped operation.
  if exists (
    select 1 from app.organization_memberships other
    where other.profile_id = target_athlete_profile_id
      and other.id <> membership_id
  ) then
    has_profile_references := true;
  end if;

  if athlete_status <> 'pending_activation'
     or profile_auth_user_id is not null
     or has_matching_auth_identity
     or has_group_links
     or has_activation_activity
     or has_profile_references then
    update app.athlete_profiles
       set status = 'archived', updated_at = now()
     where id = target_athlete_profile_id
       and organization_id = target_organization_id;
    update app.organization_memberships
       set status = 'closed', closed_at = coalesce(closed_at, now()), updated_at = now()
     where id = membership_id;
    update app.auth_sessions
       set revoked_at = coalesce(revoked_at, now()),
           revocation_reason = coalesce(revocation_reason, 'athlete_archived')
     where profile_id = target_athlete_profile_id
       and organization_id = target_organization_id
       and revoked_at is null;
    return query select 'archived', 'identity_or_history_preserved';
    return;
  end if;

  -- Remove only the unused pending invitation and rows belonging to this
  -- never-activated profile. Every recorded attempt/reference takes archive.
  delete from app.activation_invitations
   where profile_id = target_athlete_profile_id
     and organization_id = target_organization_id
     and status = 'pending';
  delete from app.organization_memberships where id = membership_id;
  delete from app.athlete_profiles
   where id = target_athlete_profile_id
     and organization_id = target_organization_id;
  delete from app.profiles where id = target_athlete_profile_id;
  return query select 'deleted', 'never_activated_without_references';
end;
$$;

revoke all on function app.remove_athlete_safely(uuid, uuid)
  from public, anon, authenticated, service_role;
grant execute on function app.remove_athlete_safely(uuid, uuid) to sysap_api;

comment on function app.remove_athlete_safely(uuid, uuid) is
  'Owner-only tenant-scoped athlete removal. Hard delete is limited to a never-activated, unreferenced profile; all other cases are archived and existing identity/history are preserved.';

commit;
