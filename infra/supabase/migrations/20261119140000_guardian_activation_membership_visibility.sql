begin;

-- Guardian activation is a public, proof-based flow. Permit only lookup of a
-- pending guardian membership while its own unexpired invitation is pending;
-- do not grant organization-wide membership visibility to that flow.
create policy select_guardian_membership_for_activation
  on app.organization_memberships
  for select to sysap_api
  using (
    current_setting('sysap.guardian_activation_flow', true) = 'true'
    and role = 'guardian'
    and status = 'pending_activation'
    and exists (
      select 1
      from app.guardian_profiles guardian
      join app.guardian_invitations invitation
        on invitation.organization_id = guardian.organization_id
       and invitation.guardian_profile_id = guardian.id
      where guardian.profile_id = organization_memberships.profile_id
        and guardian.organization_id = organization_memberships.organization_id
        and invitation.status = 'pending'
        and invitation.expires_at > now()
    )
  );

commit;

-- Rollback: drop only select_guardian_membership_for_activation. This restores
-- the prior behavior, where activation cannot find pending guardian accounts.
