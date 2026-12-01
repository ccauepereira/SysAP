begin;

-- Avoid recursive RLS evaluation between organization_memberships,
-- guardian_profiles and guardian_invitations. The API resolves the invitation
-- first, then sets this transaction-local profile id before checking the
-- pending guardian membership. The value is never accepted from the client.
drop policy if exists select_guardian_membership_for_activation
  on app.organization_memberships;

create policy select_guardian_membership_for_activation
  on app.organization_memberships
  for select to sysap_api
  using (
    current_setting('sysap.guardian_activation_flow', true) = 'true'
    and role = 'guardian'
    and status = 'pending_activation'
    and profile_id::text = current_setting('sysap.guardian_activation_profile_id', true)
  );

commit;

-- Rollback: drop this policy and restore the previous
-- select_guardian_membership_for_activation definition from
-- 20261119140000_guardian_activation_membership_visibility.sql. Restoring the
-- old policy reintroduces recursive RLS evaluation for guardian activation.
