-- Manual finance only. Days 29-31, short-month adjustment, partial payments,
-- waivers, corrections, termination and future charges require product decisions.
-- Forward-only once used: dropping these tables destroys financial history;
-- any rollback after data exists requires an approved archival/compensation plan.
begin;

create unique index finance_athlete_profiles_org_id_idx on app.athlete_profiles (organization_id, id);

create table app.finance_settings (
  organization_id uuid not null references app.organizations(id) on delete restrict,
  athlete_profile_id uuid not null,
  amount_cents bigint not null check (amount_cents > 0),
  due_day smallint not null check (due_day between 1 and 28),
  updated_by_membership_id uuid not null,
  updated_at timestamptz not null default now(),
  primary key (organization_id, athlete_profile_id),
  foreign key (organization_id, athlete_profile_id) references app.athlete_profiles(organization_id, id) on delete restrict,
  foreign key (organization_id, athlete_profile_id) references app.organization_memberships(organization_id, profile_id) on delete restrict,
  foreign key (organization_id, updated_by_membership_id) references app.organization_memberships(organization_id, id) on delete restrict
);

create table app.finance_settings_history (
  id bigint generated always as identity primary key,
  organization_id uuid not null,
  athlete_profile_id uuid not null,
  amount_cents bigint not null check (amount_cents > 0),
  due_day smallint not null check (due_day between 1 and 28),
  operator_membership_id uuid not null,
  recorded_at timestamptz not null default now(),
  foreign key (organization_id, athlete_profile_id) references app.finance_settings(organization_id, athlete_profile_id) on delete restrict,
  foreign key (organization_id, operator_membership_id) references app.organization_memberships(organization_id, id) on delete restrict
);

create table app.finance_charges (
  id uuid primary key default gen_random_uuid(),
  organization_id uuid not null,
  athlete_profile_id uuid not null,
  competence date not null check (extract(day from competence) = 1),
  due_date date not null check (date_trunc('month', due_date::timestamp) = competence::timestamp),
  amount_cents bigint not null check (amount_cents > 0),
  created_by_membership_id uuid not null,
  created_at timestamptz not null default now(),
  unique (organization_id, athlete_profile_id, competence),
  unique (organization_id, id, amount_cents),
  foreign key (organization_id, athlete_profile_id) references app.finance_settings(organization_id, athlete_profile_id) on delete restrict,
  foreign key (organization_id, created_by_membership_id) references app.organization_memberships(organization_id, id) on delete restrict
);

create table app.finance_payments (
  id uuid primary key default gen_random_uuid(),
  organization_id uuid not null,
  charge_id uuid not null,
  amount_cents bigint not null check (amount_cents > 0),
  paid_on date not null,
  method text not null check (length(trim(method)) between 1 and 80),
  note text not null default '' check (length(note) <= 500),
  recorded_by_membership_id uuid not null,
  recorded_at timestamptz not null default now(),
  unique (organization_id, charge_id),
  foreign key (organization_id, charge_id, amount_cents) references app.finance_charges(organization_id, id, amount_cents) on delete restrict,
  foreign key (organization_id, recorded_by_membership_id) references app.organization_memberships(organization_id, id) on delete restrict
);
create index finance_charges_athlete_idx on app.finance_charges (organization_id, athlete_profile_id, competence desc);

-- Both functions run under the API role and the current transaction's RLS.
create function app.finance_is_owner() returns boolean language sql stable security invoker
set search_path = pg_catalog, app as $$
  select exists (
    select 1 from app.organization_memberships m
    join app.profiles p on p.id = m.profile_id
    join app.auth_sessions s on s.profile_id = p.id
    join app.organizations o on o.id = m.organization_id
    where m.organization_id = app.current_tenant_id() and m.role = 'owner' and m.status = 'active'
      and o.status = 'active' and p.auth_user_id = app.current_auth_subject_id()
      and p.suspended_at is null and s.session_id = app.current_auth_session_id() and s.organization_id = m.organization_id
      and s.revoked_at is null and s.assurance_level = 'aal2'
      and exists (select 1 from app.mfa_factors f where f.profile_id = p.id and f.status = 'verified')
  )
$$;
create function app.finance_is_athlete(target_profile_id uuid) returns boolean language sql stable security invoker
set search_path = pg_catalog, app as $$
  select exists (
    select 1 from app.organization_memberships m
    join app.profiles p on p.id = m.profile_id
    join app.auth_sessions s on s.profile_id = p.id
    join app.organizations o on o.id = m.organization_id
    join app.athlete_profiles ap on ap.id = p.id and ap.organization_id = m.organization_id
    where m.organization_id = app.current_tenant_id() and m.role = 'athlete' and m.status = 'active'
      and o.status = 'active' and ap.status = 'activated' and p.id = target_profile_id
      and p.auth_user_id = app.current_auth_subject_id() and p.suspended_at is null
      and s.session_id = app.current_auth_session_id() and s.organization_id = m.organization_id and s.revoked_at is null
  )
$$;
revoke all on function app.finance_is_owner(), app.finance_is_athlete(uuid) from public, anon, authenticated, service_role;
grant execute on function app.finance_is_owner(), app.finance_is_athlete(uuid) to sysap_api;

alter table app.finance_settings enable row level security;
alter table app.finance_settings force row level security;
alter table app.finance_settings_history enable row level security;
alter table app.finance_settings_history force row level security;
alter table app.finance_charges enable row level security;
alter table app.finance_charges force row level security;
alter table app.finance_payments enable row level security;
alter table app.finance_payments force row level security;
revoke all on app.finance_settings, app.finance_settings_history, app.finance_charges, app.finance_payments from public, anon, authenticated, service_role;
grant select, insert, update on app.finance_settings to sysap_api;
grant select, insert on app.finance_settings_history, app.finance_charges, app.finance_payments to sysap_api;
grant usage on sequence app.finance_settings_history_id_seq to sysap_api;

create policy finance_settings_owner on app.finance_settings for all to sysap_api
  using (organization_id = app.current_tenant_id() and app.finance_is_owner())
  with check (organization_id = app.current_tenant_id() and app.finance_is_owner());
create policy finance_settings_history_owner on app.finance_settings_history for all to sysap_api
  using (organization_id = app.current_tenant_id() and app.finance_is_owner())
  with check (organization_id = app.current_tenant_id() and app.finance_is_owner());
create policy finance_charges_owner on app.finance_charges for all to sysap_api
  using (organization_id = app.current_tenant_id() and app.finance_is_owner())
  with check (organization_id = app.current_tenant_id() and app.finance_is_owner());
create policy finance_charges_athlete on app.finance_charges for select to sysap_api
  using (organization_id = app.current_tenant_id() and app.finance_is_athlete(athlete_profile_id));
create policy finance_payments_owner on app.finance_payments for all to sysap_api
  using (organization_id = app.current_tenant_id() and app.finance_is_owner())
  with check (organization_id = app.current_tenant_id() and app.finance_is_owner());
create policy finance_payments_athlete on app.finance_payments for select to sysap_api
  using (organization_id = app.current_tenant_id() and exists (
    select 1 from app.finance_charges c where c.organization_id = finance_payments.organization_id
      and c.id = finance_payments.charge_id and app.finance_is_athlete(c.athlete_profile_id)
  ));
commit;
