-- In-app notices are an inbox, not an external delivery channel.
-- One notice per athlete and occurrence prevents duplicate messages on retries.
create table app.athlete_training_notices (
  id uuid primary key default gen_random_uuid(),
  organization_id uuid not null references app.organizations(id) on delete restrict,
  athlete_profile_id uuid not null references app.athlete_profiles(id) on delete restrict,
  training_session_id uuid not null references app.training_sessions(id) on delete restrict,
  created_at timestamptz not null default now(),
  unique (organization_id, training_session_id, athlete_profile_id)
);

create index athlete_training_notices_recipient_idx
  on app.athlete_training_notices (organization_id, athlete_profile_id, created_at desc);

alter table app.athlete_training_notices enable row level security;
alter table app.athlete_training_notices force row level security;
revoke all on app.athlete_training_notices from public, anon, authenticated, service_role;
grant select on app.athlete_training_notices to sysap_api;

-- The only write path is this narrowly scoped definer function. Direct table
-- inserts remain unavailable to the API role, while the function revalidates
-- the owner, tenant, occurrence and active athlete links before inserting.
create function app.create_athlete_training_notices(
  target_organization_id uuid,
  target_training_session_id uuid
)
returns void
language plpgsql
volatile
security definer
set search_path = pg_catalog, app
as $$
begin
  if target_organization_id is distinct from app.current_tenant_id()
     or not exists (
       select 1
       from app.organization_memberships m
       join app.profiles p on p.id = m.profile_id
       where m.organization_id = target_organization_id
         and m.role = 'owner'
         and m.status = 'active'
         and p.auth_user_id = app.current_auth_subject_id()
     ) then
    raise exception using errcode = '42501', message = 'access denied';
  end if;

  if not exists (
    select 1 from app.training_sessions s
    where s.organization_id = target_organization_id
      and s.id = target_training_session_id
  ) then
    raise exception using errcode = 'P0002', message = 'training session not found';
  end if;

  insert into app.athlete_training_notices
    (organization_id, athlete_profile_id, training_session_id)
  select s.organization_id, ga.athlete_profile_id, s.id
  from app.training_sessions s
  join app.training_group_athletes ga
    on ga.organization_id = s.organization_id
   and ga.training_group_id = s.training_group_id
   and ga.ended_at is null
  join app.athlete_profiles ap
    on ap.id = ga.athlete_profile_id
   and ap.organization_id = ga.organization_id
   and ap.status = 'activated'
  join app.organization_memberships m
    on m.organization_id = ga.organization_id
   and m.profile_id = ga.athlete_profile_id
   and m.role = 'athlete'
   and m.status = 'active'
  where s.organization_id = target_organization_id
    and s.id = target_training_session_id
  on conflict (organization_id, training_session_id, athlete_profile_id) do nothing;
end;
$$;
revoke all on function app.create_athlete_training_notices(uuid, uuid)
  from public, anon, authenticated, service_role;
grant execute on function app.create_athlete_training_notices(uuid, uuid)
  to sysap_api;

create policy athlete_training_notices_recipient_select
  on app.athlete_training_notices for select to sysap_api
  using (
    organization_id = app.current_tenant_id()
    and exists (
      select 1
      from app.profiles p
      join app.organization_memberships m on m.profile_id = p.id
        and m.organization_id = athlete_training_notices.organization_id
        and m.role = 'athlete' and m.status = 'active'
      where p.id = athlete_training_notices.athlete_profile_id
        and p.auth_user_id = app.current_auth_subject_id()
    )
  );
