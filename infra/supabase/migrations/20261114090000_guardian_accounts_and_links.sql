begin;

-- Additive migration. No existing athlete, account, membership, or contact is
-- auto-linked. Rollback requires a deliberate retirement after guardian
-- accounts and relationships have been exported and all sessions expired.

alter table app.organization_memberships
  drop constraint if exists organization_memberships_role_check;
alter table app.organization_memberships
  add constraint organization_memberships_role_check
  check (role in ('owner', 'trainer', 'athlete', 'guardian'));

-- The earlier finance migration provides the non-partial unique index on
-- athlete_profiles(organization_id, id), reused by the organization-scoped FK.

create table app.guardian_profiles (
  id uuid primary key default gen_random_uuid(),
  organization_id uuid not null,
  profile_id uuid not null,
  access_identifier text not null check (access_identifier ~ '^[0-9]{10}$'),
  email text not null check (length(trim(email)) between 3 and 254),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  constraint guardian_profiles_org_id_key unique (organization_id, id),
  constraint guardian_profiles_org_profile_key unique (organization_id, profile_id),
  constraint guardian_profiles_access_identifier_key unique (access_identifier),
  constraint guardian_profiles_profile_fkey foreign key (profile_id) references app.profiles(id) on delete restrict,
  constraint guardian_profiles_org_fkey foreign key (organization_id) references app.organizations(id) on delete restrict
);
create unique index guardian_profiles_email_ci_key on app.guardian_profiles (lower(email));
alter table app.guardian_profiles enable row level security;
alter table app.guardian_profiles force row level security;
revoke all on app.guardian_profiles from public, anon, authenticated, service_role;
grant select, insert, update on app.guardian_profiles to sysap_api;
create policy guardian_profiles_tenant_select on app.guardian_profiles
  for select to sysap_api using (
    organization_id = app.current_tenant_id()
    or (current_setting('sysap.guardian_activation_flow', true) = 'true')
    or exists (select 1 from app.profiles p where p.id = guardian_profiles.profile_id and p.auth_user_id = app.current_auth_subject_id())
  );
create policy guardian_profiles_owner_insert on app.guardian_profiles
  for insert to sysap_api with check (
    organization_id = app.current_tenant_id()
    and exists (select 1 from app.organization_memberships m join app.profiles p on p.id = m.profile_id
      where m.organization_id = guardian_profiles.organization_id
        and p.auth_user_id = app.current_auth_subject_id() and m.role = 'owner' and m.status = 'active')
  );
create policy guardian_profiles_activation_select on app.guardian_profiles
  for select to sysap_api using (current_setting('sysap.guardian_activation_flow', true) = 'true');
create policy guardian_profiles_activation_update on app.guardian_profiles
  for update to sysap_api using (current_setting('sysap.guardian_activation_flow', true) = 'true')
  with check (current_setting('sysap.guardian_activation_flow', true) = 'true');
create policy guardian_profiles_invitation_select on app.guardian_profiles
  for select to sysap_api using (current_setting('sysap.guardian_invitation_flow', true) = 'true');
create policy guardian_profiles_invitation_insert on app.guardian_profiles
  for insert to sysap_api with check (current_setting('sysap.guardian_invitation_flow', true) = 'true');

create table app.guardian_athlete_links (
  id uuid primary key default gen_random_uuid(),
  organization_id uuid not null,
  guardian_profile_id uuid not null,
  athlete_profile_id uuid not null,
  relationship_label text not null check (length(trim(relationship_label)) between 1 and 80),
  is_legal_guardian boolean not null default false,
  has_financial_access boolean not null default false,
  status text not null default 'active' check (status in ('active', 'closed')),
  authorized_by_profile_id uuid not null references app.profiles(id) on delete restrict,
  authorized_at timestamptz not null default now(),
  closed_by_profile_id uuid references app.profiles(id) on delete restrict,
  closed_at timestamptz,
  created_at timestamptz not null default now(),
  constraint guardian_athlete_links_org_guardian_fkey
    foreign key (organization_id, guardian_profile_id) references app.guardian_profiles(organization_id, id) on delete restrict,
  constraint guardian_athlete_links_org_athlete_fkey
    foreign key (organization_id, athlete_profile_id) references app.athlete_profiles(organization_id, id) on delete restrict,
  constraint guardian_athlete_links_state_check
    check ((status = 'active' and closed_at is null and closed_by_profile_id is null)
        or (status = 'closed' and closed_at is not null and closed_by_profile_id is not null))
);
create unique index guardian_athlete_links_active_key
  on app.guardian_athlete_links(organization_id, guardian_profile_id, athlete_profile_id)
  where status = 'active';
create index guardian_athlete_links_athlete_active_idx
  on app.guardian_athlete_links(organization_id, athlete_profile_id)
  where status = 'active';
alter table app.guardian_athlete_links enable row level security;
alter table app.guardian_athlete_links force row level security;
revoke all on app.guardian_athlete_links from public, anon, authenticated, service_role;
grant select, insert, update on app.guardian_athlete_links to sysap_api;
create policy guardian_links_tenant_select on app.guardian_athlete_links
  for select to sysap_api using (
    organization_id = app.current_tenant_id()
    or exists (select 1 from app.guardian_profiles gp join app.profiles p on p.id = gp.profile_id
      where gp.organization_id = guardian_athlete_links.organization_id
        and gp.id = guardian_athlete_links.guardian_profile_id
        and p.auth_user_id = app.current_auth_subject_id())
  );
create policy guardian_links_owner_insert on app.guardian_athlete_links
  for insert to sysap_api with check (
    organization_id = app.current_tenant_id()
    and exists (select 1 from app.organization_memberships m join app.profiles p on p.id = m.profile_id
      where m.organization_id = guardian_athlete_links.organization_id
        and p.auth_user_id = app.current_auth_subject_id() and m.role = 'owner' and m.status = 'active')
  );
create policy guardian_links_owner_update on app.guardian_athlete_links
  for update to sysap_api using (
    organization_id = app.current_tenant_id()
    and exists (select 1 from app.organization_memberships m join app.profiles p on p.id = m.profile_id
      where m.organization_id = guardian_athlete_links.organization_id
        and p.auth_user_id = app.current_auth_subject_id() and m.role = 'owner' and m.status = 'active')
  ) with check (organization_id = app.current_tenant_id());

create table app.guardian_invitations (
  id uuid primary key default gen_random_uuid(),
  organization_id uuid not null,
  guardian_profile_id uuid not null,
  invited_by_profile_id uuid not null references app.profiles(id) on delete restrict,
  status text not null default 'pending' check (status in ('pending', 'consumed', 'revoked', 'expired')),
  expires_at timestamptz not null,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  constraint guardian_invitations_org_id_key unique (organization_id, id),
  constraint guardian_invitations_guardian_fkey foreign key (organization_id, guardian_profile_id)
    references app.guardian_profiles(organization_id, id) on delete restrict
);
create unique index guardian_invitations_one_pending_idx
  on app.guardian_invitations(organization_id, guardian_profile_id) where status = 'pending';
alter table app.guardian_invitations enable row level security;
alter table app.guardian_invitations force row level security;
revoke all on app.guardian_invitations from public, anon, authenticated, service_role;
grant select, insert, update on app.guardian_invitations to sysap_api;
create policy guardian_invitations_owner_access on app.guardian_invitations
  for all to sysap_api using (
    organization_id = app.current_tenant_id()
    and exists (select 1 from app.organization_memberships m join app.profiles p on p.id = m.profile_id
      where m.organization_id = guardian_invitations.organization_id
        and p.auth_user_id = app.current_auth_subject_id() and m.role = 'owner' and m.status = 'active')
  ) with check (
    organization_id = app.current_tenant_id()
    and exists (select 1 from app.organization_memberships m join app.profiles p on p.id = m.profile_id
      where m.organization_id = guardian_invitations.organization_id
        and p.auth_user_id = app.current_auth_subject_id() and m.role = 'owner' and m.status = 'active')
  );
create policy guardian_invitations_activation_access on app.guardian_invitations
  for all to sysap_api using (current_setting('sysap.guardian_activation_flow', true) = 'true')
  with check (current_setting('sysap.guardian_activation_flow', true) = 'true');
create policy guardian_invitations_invitation_access on app.guardian_invitations
  for all to sysap_api using (current_setting('sysap.guardian_invitation_flow', true) = 'true')
  with check (current_setting('sysap.guardian_invitation_flow', true) = 'true');

create table app.guardian_activation_challenges (
  id uuid primary key default gen_random_uuid(),
  invitation_id uuid not null references app.guardian_invitations(id) on delete restrict,
  code_hmac bytea not null check (octet_length(code_hmac) = 32),
  expires_at timestamptz not null,
  attempts integer not null default 0 check (attempts between 0 and 5),
  invalidated_at timestamptz,
  consumed_at timestamptz,
  created_at timestamptz not null default now()
);
create unique index guardian_activation_challenge_active_idx
  on app.guardian_activation_challenges(invitation_id)
  where invalidated_at is null and consumed_at is null;
alter table app.guardian_activation_challenges enable row level security;
alter table app.guardian_activation_challenges force row level security;
revoke all on app.guardian_activation_challenges from public, anon, authenticated, service_role;
grant select, insert, update on app.guardian_activation_challenges to sysap_api;
create policy guardian_activation_challenges_flow on app.guardian_activation_challenges
  for all to sysap_api using (current_setting('sysap.guardian_activation_flow', true) = 'true')
  with check (current_setting('sysap.guardian_activation_flow', true) = 'true');

create table app.guardian_activation_proofs (
  id uuid primary key default gen_random_uuid(),
  invitation_id uuid not null references app.guardian_invitations(id) on delete restrict,
  proof_hmac bytea not null check (octet_length(proof_hmac) = 32),
  expires_at timestamptz not null,
  consumed_at timestamptz,
  created_at timestamptz not null default now()
);
create unique index guardian_activation_proof_active_idx
  on app.guardian_activation_proofs(invitation_id) where consumed_at is null;
alter table app.guardian_activation_proofs enable row level security;
alter table app.guardian_activation_proofs force row level security;
revoke all on app.guardian_activation_proofs from public, anon, authenticated, service_role;
grant select, insert, update on app.guardian_activation_proofs to sysap_api;
create policy guardian_activation_proofs_flow on app.guardian_activation_proofs
  for all to sysap_api using (current_setting('sysap.guardian_activation_flow', true) = 'true')
  with check (current_setting('sysap.guardian_activation_flow', true) = 'true');

create policy insert_guardian_login_enrollment_for_activation
  on app.login_enrollments for insert to sysap_api
  with check (
    current_setting('sysap.guardian_activation_flow', true) = 'true'
    and exists (select 1 from app.guardian_profiles gp
      join app.organization_memberships m on m.organization_id = gp.organization_id and m.profile_id = gp.profile_id
      where gp.access_identifier = login_enrollments.enrollment_number
        and gp.profile_id = login_enrollments.profile_id
        and gp.organization_id = login_enrollments.organization_id
        and m.role = 'guardian' and m.status = 'pending_activation')
  );

create policy insert_guardian_profile_for_invitation on app.profiles
  for insert to sysap_api with check (current_setting('sysap.guardian_invitation_flow', true) = 'true');
create policy select_guardian_profile_for_activation on app.profiles
  for select to sysap_api using (
    current_setting('sysap.guardian_activation_flow', true) = 'true'
    and auth_user_id is null
    and profiles.id::text = current_setting('sysap.guardian_activation_profile_id', true)
  );
create policy update_guardian_profile_for_activation on app.profiles
  for update to sysap_api using (
    current_setting('sysap.guardian_activation_flow', true) = 'true'
    and auth_user_id is null
    and profiles.id::text = current_setting('sysap.guardian_activation_profile_id', true)
  ) with check (
    current_setting('sysap.guardian_activation_flow', true) = 'true'
    and auth_user_id is not null
    and profiles.id::text = current_setting('sysap.guardian_activation_profile_id', true)
  );
create policy insert_guardian_membership_for_invitation on app.organization_memberships
  for insert to sysap_api with check (current_setting('sysap.guardian_invitation_flow', true) = 'true');
create policy insert_guardian_login_enrollment_for_invitation on app.login_enrollments
  for insert to sysap_api with check (current_setting('sysap.guardian_invitation_flow', true) = 'true');
create policy update_guardian_membership_for_activation on app.organization_memberships
  for update to sysap_api using (
    current_setting('sysap.guardian_activation_flow', true) = 'true'
    and role='guardian' and status='pending_activation'
    and profile_id::text = current_setting('sysap.guardian_activation_profile_id', true)
  ) with check (
    current_setting('sysap.guardian_activation_flow', true) = 'true'
    and role='guardian' and status='active'
    and profile_id::text = current_setting('sysap.guardian_activation_profile_id', true)
  );

create or replace function app.enforce_minor_guardian_link()
returns trigger
language plpgsql
set search_path = ''
as $$
declare
  athlete_org uuid;
  athlete_id uuid;
  athlete_birth_date date;
begin
  if tg_table_name = 'athlete_profiles' then
    athlete_org := new.organization_id;
    athlete_id := new.id;
    athlete_birth_date := new.birth_date;
  else
    athlete_org := new.organization_id;
    athlete_id := new.athlete_profile_id;
    select a.birth_date into athlete_birth_date from app.athlete_profiles a
      where a.organization_id = athlete_org and a.id = athlete_id;
  end if;

  if athlete_birth_date is not null
     and athlete_birth_date > (pg_catalog.timezone('America/Fortaleza', pg_catalog.now()))::date - interval '15 years'
     and not exists (select 1 from app.guardian_athlete_links l
       where l.organization_id = athlete_org and l.athlete_profile_id = athlete_id and l.status = 'active') then
    raise exception using errcode = '23514', constraint = 'athlete_minor_guardian_required',
      message = 'athlete under 15 requires an authorized guardian link';
  end if;
  return null;
end;
$$;

create constraint trigger athlete_minor_guardian_required
  after insert or update of birth_date on app.athlete_profiles
  deferrable initially deferred for each row execute function app.enforce_minor_guardian_link();
create constraint trigger guardian_link_preserves_minor_requirement
  after insert or update of status on app.guardian_athlete_links
  deferrable initially deferred for each row execute function app.enforce_minor_guardian_link();

commit;
