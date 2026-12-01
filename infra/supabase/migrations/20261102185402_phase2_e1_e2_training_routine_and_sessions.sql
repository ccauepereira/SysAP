-- E1/E2: weekly routines, historical group membership and dated sessions.
-- Existing groups retain a NULL location and no schedule until an owner edits them.
alter table app.training_groups
  add column location text;

alter table app.training_group_athletes
  add column ended_at timestamptz,
  add column ended_reason text;

alter table app.training_group_athletes
  drop constraint training_group_athletes_organization_id_training_group_id_a_key;

create unique index training_group_athletes_one_active_link_idx
  on app.training_group_athletes (organization_id, training_group_id, athlete_profile_id)
  where ended_at is null;

create table app.training_group_schedules (
  organization_id uuid not null,
  training_group_id uuid not null,
  weekday smallint not null check (weekday between 0 and 6),
  starts_at time not null,
  ends_at time not null,
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  primary key (organization_id, training_group_id, weekday),
  foreign key (organization_id, training_group_id)
    references app.training_groups (organization_id, id) on delete cascade,
  check (starts_at < ends_at)
);

create table app.training_sessions (
  id uuid primary key default gen_random_uuid(),
  organization_id uuid not null,
  training_group_id uuid not null,
  session_date date not null,
  starts_at time not null,
  ends_at time not null,
  location text,
  status text not null default 'confirmed'
    check (status in ('confirmed', 'changed', 'cancelled')),
  reason text,
  is_extraordinary boolean not null default false,
  created_by_profile_id uuid not null references app.profiles(id),
  updated_by_profile_id uuid not null references app.profiles(id),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  foreign key (organization_id, training_group_id)
    references app.training_groups (organization_id, id) on delete restrict,
  check (starts_at < ends_at),
  check ((status = 'confirmed' and reason is null) or status <> 'confirmed'),
  check (is_extraordinary or status <> 'confirmed')
);

create table app.training_group_schedule_history (
  id uuid primary key default gen_random_uuid(),
  organization_id uuid not null,
  training_group_id uuid not null,
  group_name text not null,
  location text,
  schedule jsonb not null,
  changed_by_profile_id uuid not null references app.profiles(id),
  changed_at timestamptz not null default now(),
  foreign key (organization_id, training_group_id)
    references app.training_groups (organization_id, id) on delete restrict
);

create table app.training_session_history (
  id uuid primary key default gen_random_uuid(),
  organization_id uuid not null,
  training_session_id uuid,
  training_group_id uuid not null,
  session_date date not null,
  starts_at time not null,
  ends_at time not null,
  location text,
  status text not null,
  reason text,
  is_extraordinary boolean not null,
  changed_by_profile_id uuid not null references app.profiles(id),
  changed_at timestamptz not null default now(),
  foreign key (organization_id, training_group_id)
    references app.training_groups (organization_id, id) on delete restrict
);

-- A dated row for a recurring workout is an explicit override; there can be
-- only one such override per group/day. Extraordinary workouts are distinct
-- rows but cannot duplicate the same group/date/start time.
create unique index training_sessions_one_override_per_group_date_idx
  on app.training_sessions (organization_id, training_group_id, session_date)
  where is_extraordinary = false;
create unique index training_sessions_no_duplicate_extraordinary_idx
  on app.training_sessions (organization_id, training_group_id, session_date, starts_at)
  where is_extraordinary = true;
create index training_sessions_org_date_group_idx
  on app.training_sessions (organization_id, session_date, training_group_id);

alter table app.training_group_schedules enable row level security;
alter table app.training_group_schedules force row level security;
alter table app.training_sessions enable row level security;
alter table app.training_sessions force row level security;
alter table app.training_group_schedule_history enable row level security;
alter table app.training_group_schedule_history force row level security;
alter table app.training_session_history enable row level security;
alter table app.training_session_history force row level security;

revoke all on app.training_group_schedules, app.training_sessions
  from public, anon, authenticated, service_role;
grant select, insert, update, delete on app.training_group_schedules to sysap_api;
grant select, insert, update on app.training_sessions to sysap_api;
grant select, insert on app.training_group_schedule_history, app.training_session_history to sysap_api;
grant update on app.training_group_athletes to sysap_api;
grant update on app.training_groups to sysap_api;

-- Profile self-select policies intentionally hide tenant-wide profiles. This
-- narrowly scoped definer predicate avoids reintroducing the RLS recursion
-- that caused the earlier tenant-wide profile policy to be removed.
create function app.current_subject_is_owner_for_athlete(target_profile_id uuid)
returns boolean
language sql
stable
security definer
set search_path = pg_catalog, app
as $$
  select exists (
    select 1
    from app.athlete_profiles athlete
    join app.organization_memberships athlete_membership
      on athlete_membership.profile_id = athlete.id
     and athlete_membership.organization_id = athlete.organization_id
     and athlete_membership.role = 'athlete'
     and athlete_membership.status = 'active'
    join app.organization_memberships owner_membership
      on owner_membership.organization_id = athlete.organization_id
     and owner_membership.role = 'owner'
     and owner_membership.status = 'active'
    join app.profiles owner_profile
      on owner_profile.id = owner_membership.profile_id
     and owner_profile.auth_user_id = app.current_auth_subject_id()
    where athlete.id = target_profile_id
      and athlete.status = 'activated'
      and athlete.organization_id = app.current_tenant_id()
  );
$$;
revoke all on function app.current_subject_is_owner_for_athlete(uuid)
  from public, anon, authenticated, service_role;
grant execute on function app.current_subject_is_owner_for_athlete(uuid) to sysap_api;

create policy select_activated_athlete_name_for_owner
  on app.profiles for select to sysap_api
  using (app.current_subject_is_owner_for_athlete(id));
create policy update_activated_athlete_name_for_owner
  on app.profiles for update to sysap_api
  using (app.current_subject_is_owner_for_athlete(id))
  with check (app.current_subject_is_owner_for_athlete(id));
grant update (full_name, updated_at) on app.profiles to sysap_api;

create policy update_activated_athlete_data_for_owner
  on app.athlete_profiles for update to sysap_api
  using (
    organization_id = app.current_tenant_id()
    and status = 'activated'
    and exists (
      select 1 from app.organization_memberships m
      join app.profiles p on p.id = m.profile_id
      where m.organization_id = athlete_profiles.organization_id
        and m.role = 'owner' and m.status = 'active'
        and p.auth_user_id = app.current_auth_subject_id()
    )
  )
  with check (
    organization_id = app.current_tenant_id()
    and status = 'activated'
    and exists (
      select 1 from app.organization_memberships m
      join app.profiles p on p.id = m.profile_id
      where m.organization_id = athlete_profiles.organization_id
        and m.role = 'owner' and m.status = 'active'
        and p.auth_user_id = app.current_auth_subject_id()
    )
  );

create policy training_group_schedules_tenant_select
  on app.training_group_schedules for select to sysap_api
  using (organization_id = app.current_tenant_id());
create policy training_group_schedules_owner_write
  on app.training_group_schedules for all to sysap_api
  using (
    organization_id = app.current_tenant_id()
    and exists (
      select 1 from app.organization_memberships m
      join app.profiles p on p.id = m.profile_id
      where m.organization_id = training_group_schedules.organization_id
        and m.role = 'owner' and m.status = 'active'
        and p.auth_user_id = app.current_auth_subject_id()
    )
  )
  with check (
    organization_id = app.current_tenant_id()
    and exists (
      select 1 from app.organization_memberships m
      join app.profiles p on p.id = m.profile_id
      where m.organization_id = training_group_schedules.organization_id
        and m.role = 'owner' and m.status = 'active'
        and p.auth_user_id = app.current_auth_subject_id()
    )
  );

create policy training_groups_owner_update
  on app.training_groups for update to sysap_api
  using (
    organization_id = app.current_tenant_id()
    and exists (
      select 1 from app.organization_memberships m
      join app.profiles p on p.id = m.profile_id
      where m.organization_id = training_groups.organization_id
        and m.role = 'owner' and m.status = 'active'
        and p.auth_user_id = app.current_auth_subject_id()
    )
  )
  with check (
    organization_id = app.current_tenant_id()
    and exists (
      select 1 from app.organization_memberships m
      join app.profiles p on p.id = m.profile_id
      where m.organization_id = training_groups.organization_id
        and m.role = 'owner' and m.status = 'active'
        and p.auth_user_id = app.current_auth_subject_id()
    )
  );

create policy training_sessions_tenant_select
  on app.training_sessions for select to sysap_api
  using (organization_id = app.current_tenant_id());
create policy training_sessions_owner_write
  on app.training_sessions for all to sysap_api
  using (
    organization_id = app.current_tenant_id()
    and exists (
      select 1 from app.organization_memberships m
      join app.profiles p on p.id = m.profile_id
      where m.organization_id = training_sessions.organization_id
        and m.role = 'owner' and m.status = 'active'
        and p.auth_user_id = app.current_auth_subject_id()
    )
  )
  with check (
    organization_id = app.current_tenant_id()
    and exists (
      select 1 from app.organization_memberships m
      join app.profiles p on p.id = m.profile_id
      where m.organization_id = training_sessions.organization_id
        and m.role = 'owner' and m.status = 'active'
        and p.auth_user_id = app.current_auth_subject_id()
    )
  );

create policy training_group_schedule_history_tenant_select
  on app.training_group_schedule_history for select to sysap_api
  using (organization_id = app.current_tenant_id());
create policy training_group_schedule_history_owner_insert
  on app.training_group_schedule_history for insert to sysap_api
  with check (
    organization_id = app.current_tenant_id()
    and exists (
      select 1 from app.organization_memberships m
      join app.profiles p on p.id = m.profile_id
      where m.organization_id = training_group_schedule_history.organization_id
        and m.role = 'owner' and m.status = 'active'
        and m.profile_id = training_group_schedule_history.changed_by_profile_id
        and p.auth_user_id = app.current_auth_subject_id()
    )
  );
create policy training_session_history_tenant_select
  on app.training_session_history for select to sysap_api
  using (organization_id = app.current_tenant_id());
create policy training_session_history_owner_insert
  on app.training_session_history for insert to sysap_api
  with check (
    organization_id = app.current_tenant_id()
    and exists (
      select 1 from app.organization_memberships m
      join app.profiles p on p.id = m.profile_id
      where m.organization_id = training_session_history.organization_id
        and m.role = 'owner' and m.status = 'active'
        and m.profile_id = training_session_history.changed_by_profile_id
        and p.auth_user_id = app.current_auth_subject_id()
    )
  );

create policy training_group_athletes_owner_update
  on app.training_group_athletes for update to sysap_api
  using (
    organization_id = app.current_tenant_id()
    and exists (
      select 1 from app.organization_memberships m
      join app.profiles p on p.id = m.profile_id
      where m.organization_id = training_group_athletes.organization_id
        and m.role = 'owner' and m.status = 'active'
        and p.auth_user_id = app.current_auth_subject_id()
    )
  )
  with check (
    organization_id = app.current_tenant_id()
    and exists (
      select 1 from app.organization_memberships m
      join app.profiles p on p.id = m.profile_id
      where m.organization_id = training_group_athletes.organization_id
        and m.role = 'owner' and m.status = 'active'
        and p.auth_user_id = app.current_auth_subject_id()
    )
  );

-- Existing relationships remain active; no routine is fabricated for legacy groups.
-- Rollback: drop the new tables/indexes/policies, restore uniqueness for each
-- organization/group/athlete pair if historical re-enrolments do not exist,
-- then drop the membership columns and group location. If re-enrolments do
-- exist, preserve the rows and use a forward corrective migration instead.
