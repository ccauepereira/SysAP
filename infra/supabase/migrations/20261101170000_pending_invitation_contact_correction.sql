begin;

-- Owner-only correction for pending invitations. The API additionally requires
-- administrative AAL2 and invalidates outstanding activation challenges/proofs.
create policy update_pending_athlete_contact_for_owner on app.athlete_profiles
  for update to sysap_api
  using (
    organization_id = app.current_tenant_id()
    and status = 'pending_activation'
    and exists (
      select 1
      from app.activation_invitations invitation
      join app.organization_memberships membership
        on membership.organization_id = invitation.organization_id
      join app.profiles actor on actor.id = membership.profile_id
      where invitation.profile_id = athlete_profiles.id
        and invitation.organization_id = athlete_profiles.organization_id
        and invitation.status = 'pending'
        and membership.role = 'owner'
        and membership.status = 'active'
        and actor.auth_user_id = app.current_auth_subject_id()
    )
  )
  with check (
    organization_id = app.current_tenant_id()
    and status = 'pending_activation'
    and exists (
      select 1
      from app.activation_invitations invitation
      join app.organization_memberships membership
        on membership.organization_id = invitation.organization_id
      join app.profiles actor on actor.id = membership.profile_id
      where invitation.profile_id = athlete_profiles.id
        and invitation.organization_id = athlete_profiles.organization_id
        and invitation.status = 'pending'
        and membership.role = 'owner'
        and membership.status = 'active'
        and actor.auth_user_id = app.current_auth_subject_id()
    )
  );

grant update (email, phone_e164, updated_at) on app.athlete_profiles to sysap_api;

commit;

-- Rollback: drop policy update_pending_athlete_contact_for_owner. The column
-- grant is additive and may be revoked only after checking other explicit
-- grants; the pre-existing table-level UPDATE grant remains unchanged.
