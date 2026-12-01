begin;

-- Keep only the proof-resolved guardian profile and membership visible to the
-- activation transaction while their state changes. Both ids are resolved by
-- the API from a valid, unconsumed proof; neither is accepted from the client.
drop policy if exists select_guardian_profile_for_activation on app.profiles;

create policy select_guardian_profile_for_activation on app.profiles
  for select to sysap_api using (
    current_setting('sysap.guardian_activation_flow', true) = 'true'
    and profiles.id::text = current_setting('sysap.guardian_activation_profile_id', true)
  );

drop policy if exists select_guardian_membership_for_activation
  on app.organization_memberships;

create policy select_guardian_membership_for_activation
  on app.organization_memberships
  for select to sysap_api using (
    current_setting('sysap.guardian_activation_flow', true) = 'true'
    and role = 'guardian'
    and profile_id::text = current_setting('sysap.guardian_activation_profile_id', true)
  );

commit;

-- Rollback: restore select_guardian_profile_for_activation and
-- select_guardian_membership_for_activation from their preceding migrations.
-- Those status-limited definitions can hide the target row while activation
-- changes it, so the guardian activation flow must be disabled with that
-- rollback.
