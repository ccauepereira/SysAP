-- General notices are independent of training-session notices and never send externally.
create table app.general_notices (
  id uuid primary key default gen_random_uuid(),
  organization_id uuid not null references app.organizations(id) on delete restrict,
  training_group_id uuid,
  title text not null check (char_length(btrim(title)) between 1 and 120),
  body text not null check (char_length(btrim(body)) between 1 and 4000),
  status text not null default 'draft' check (status in ('draft', 'published', 'archived')),
  changed_by_profile_id uuid not null references app.profiles(id),
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now(),
  unique (organization_id, id),
  foreign key (organization_id, training_group_id) references app.training_groups(organization_id, id) on delete restrict
);
create index general_notices_org_status_idx on app.general_notices (organization_id, status, updated_at desc);
create table app.general_notices_history (
  id bigint generated always as identity primary key,
  notice_id uuid not null,
  organization_id uuid not null references app.organizations(id) on delete restrict,
  training_group_id uuid,
  title text not null, body text not null, status text not null,
  changed_by_profile_id uuid not null references app.profiles(id),
  changed_at timestamptz not null default now(),
  foreign key (organization_id, notice_id) references app.general_notices(organization_id, id) on delete restrict,
  foreign key (organization_id, training_group_id) references app.training_groups(organization_id, id) on delete restrict
);
alter table app.general_notices enable row level security;
alter table app.general_notices force row level security;
alter table app.general_notices_history enable row level security;
alter table app.general_notices_history force row level security;
revoke all on app.general_notices, app.general_notices_history from public, anon, authenticated, service_role;
grant select, insert, update on app.general_notices to sysap_api;
grant select, insert on app.general_notices_history to sysap_api;
grant usage, select on sequence app.general_notices_history_id_seq to sysap_api;

-- BEGIN GENERAL NOTICES POLICY UPGRADE
-- The app schema is internal. The migration owner must be a trusted role able
-- to read the FORCE RLS identity tables; no client role owns these functions.
create or replace function app.general_notices_owner_authorized(target_profile_id uuid)
returns boolean language sql stable security definer set search_path = pg_catalog, app as $$
  select exists (
    select 1 from app.organization_memberships m
    join app.profiles p on p.id=m.profile_id
    join app.organizations o on o.id=m.organization_id
    join app.auth_sessions s on s.profile_id=p.id and s.organization_id=m.organization_id
    where m.organization_id=app.current_tenant_id() and m.role='owner' and m.status='active'
      and o.status='active' and p.suspended_at is null
      and p.auth_user_id=app.current_auth_subject_id()
      and (target_profile_id is null or target_profile_id=p.id)
      and s.session_id=app.current_auth_session_id() and s.revoked_at is null and s.assurance_level='aal2'
      and exists (select 1 from app.mfa_factors f where f.profile_id=p.id and f.status='verified')
  )
$$;
create or replace function app.general_notices_athlete_authorized(target_group_id uuid)
returns boolean language sql stable security definer set search_path = pg_catalog, app as $$
  select exists (
    select 1 from app.organization_memberships m
    join app.profiles p on p.id=m.profile_id
    join app.organizations o on o.id=m.organization_id
    join app.auth_sessions s on s.profile_id=p.id and s.organization_id=m.organization_id
    join app.athlete_profiles a on a.id=p.id and a.organization_id=m.organization_id
    where m.organization_id=app.current_tenant_id() and m.role='athlete' and m.status='active'
      and o.status='active' and p.suspended_at is null and a.status='activated'
      and p.auth_user_id=app.current_auth_subject_id()
      and s.session_id=app.current_auth_session_id() and s.revoked_at is null
      and (target_group_id is null or exists (
        select 1 from app.training_group_athletes ga
        join app.training_groups g on g.id=ga.training_group_id and g.organization_id=ga.organization_id
        where ga.organization_id=m.organization_id and ga.athlete_profile_id=p.id
          and ga.training_group_id=target_group_id and ga.ended_at is null and g.status='active'))
  )
$$;
revoke all on function app.general_notices_owner_authorized(uuid), app.general_notices_athlete_authorized(uuid)
  from public, anon, authenticated, service_role, sysap_api;
grant execute on function app.general_notices_owner_authorized(uuid), app.general_notices_athlete_authorized(uuid) to sysap_api;

drop policy if exists general_notices_owner on app.general_notices;
drop policy if exists general_notices_athlete_select on app.general_notices;
drop policy if exists general_notices_history_owner_select on app.general_notices_history;
drop policy if exists general_notices_history_owner_insert on app.general_notices_history;
create policy general_notices_owner on app.general_notices for all to sysap_api
  using (organization_id=app.current_tenant_id() and app.general_notices_owner_authorized(null))
  with check (organization_id=app.current_tenant_id() and app.general_notices_owner_authorized(changed_by_profile_id));
create policy general_notices_athlete_select on app.general_notices for select to sysap_api
  using (organization_id=app.current_tenant_id() and status='published' and app.general_notices_athlete_authorized(training_group_id));
create policy general_notices_history_owner_select on app.general_notices_history for select to sysap_api
  using (organization_id=app.current_tenant_id() and app.general_notices_owner_authorized(null));
create policy general_notices_history_owner_insert on app.general_notices_history for insert to sysap_api
  with check (organization_id=app.current_tenant_id() and app.general_notices_owner_authorized(changed_by_profile_id));
-- END GENERAL NOTICES POLICY UPGRADE

-- Invoker rights and the history policy require the same owner context as the write.
create function app.general_notices_record_history() returns trigger language plpgsql set search_path=pg_catalog,app as $$
begin
  insert into app.general_notices_history(notice_id, organization_id, training_group_id, title, body, status, changed_by_profile_id)
  values (new.id,new.organization_id,new.training_group_id,new.title,new.body,new.status,new.changed_by_profile_id);
  return new;
end $$;
create trigger general_notices_history_after_write after insert or update on app.general_notices
  for each row execute function app.general_notices_record_history();
-- Rollback only after preserving required audit data: drop trigger, function,
-- history table, notices table, then authorization functions. This permanently
-- removes notice history.
