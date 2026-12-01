-- Permit only the API's owner-authorized deletion path for a group that has
-- never had athlete links, sessions, or schedule/session history. Groups with
-- any such records are archived by the application instead.
-- Rollback: revoke DELETE from sysap_api and drop this policy. This migration
-- changes permissions only; it has no persistent data transition to reverse.
grant delete on app.training_groups to sysap_api;

create policy training_groups_owner_delete_if_empty
  on app.training_groups for delete to sysap_api
  using (
    organization_id = app.current_tenant_id()
    and exists (
      select 1
      from app.organization_memberships m
      join app.profiles p on p.id = m.profile_id
      where m.organization_id = training_groups.organization_id
        and m.role = 'owner' and m.status = 'active'
        and p.auth_user_id = app.current_auth_subject_id()
    )
    and not exists (
      select 1 from app.training_group_athletes ga
      where ga.organization_id = training_groups.organization_id
        and ga.training_group_id = training_groups.id
    )
    and not exists (
      select 1 from app.training_sessions s
      where s.organization_id = training_groups.organization_id
        and s.training_group_id = training_groups.id
    )
    and not exists (
      select 1 from app.training_group_schedule_history h
      where h.organization_id = training_groups.organization_id
        and h.training_group_id = training_groups.id
    )
    and not exists (
      select 1 from app.training_session_history h
      where h.organization_id = training_groups.organization_id
        and h.training_group_id = training_groups.id
    )
  );
