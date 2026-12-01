package academy

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/ccauepereira/SysAP/apps/api/internal/identity"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/auth"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/authorization"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/database"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

type financeService struct{ pool *database.Pool }

type financeInvoice struct {
	ID                 uuid.UUID     `json:"id"`
	AthleteID          uuid.UUID     `json:"athlete_id"`
	Competence         string        `json:"competence"`
	DueDate            string        `json:"due_date"`
	AmountCents        int64         `json:"amount_cents"`
	Status             financeStatus `json:"status"`
	PaidOn             *string       `json:"paid_on"`
	PaidByMembershipID *uuid.UUID    `json:"paid_by_membership_id"`
}

func (s financeService) withActor(ctx context.Context, actor auth.AuthenticatedContext, org string, owner bool, fn func(pgx.Tx, authorization.Membership) error) error {
	dbID := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: actor.SubjectID, Valid: true}, SessionID: pgtype.UUID{Bytes: actor.SessionID, Valid: true}}
	return authorization.WithMembershipContext(ctx, s.pool, dbID, org, actor.ProfileID.String(), func(tx pgx.Tx, membership authorization.Membership) error {
		var active bool
		if err := tx.QueryRow(ctx, `select exists(select 1 from app.organizations o join app.auth_sessions s on s.organization_id=o.id where o.id=$1 and o.status='active' and s.session_id=$2 and s.profile_id=$3 and s.revoked_at is null)`, org, actor.SessionID, actor.ProfileID).Scan(&active); err != nil {
			return err
		}
		if !active {
			return authorization.ErrUnauthorized
		}
		if owner {
			if membership.Role != authorization.RoleOwner {
				return authorization.ErrUnauthorized
			}
			if err := identity.RequireAdministrativeAAL2(ctx, tx, actor, string(membership.Role)); err != nil {
				return authorization.ErrUnauthorized
			}
		} else if membership.Role != authorization.RoleAthlete {
			return authorization.ErrUnauthorized
		}
		return fn(tx, membership)
	})
}

func (s financeService) configure(ctx context.Context, actor auth.AuthenticatedContext, org string, athlete uuid.UUID, amount int64, day int) error {
	if athlete == uuid.Nil {
		return errFinanceInvalid
	}
	if err := validateFinanceSettings(amount, day); err != nil {
		return err
	}
	return s.withActor(ctx, actor, org, true, func(tx pgx.Tx, m authorization.Membership) error {
		var valid bool
		if err := tx.QueryRow(ctx, `select exists(select 1 from app.athlete_profiles ap join app.organization_memberships m on m.organization_id=ap.organization_id and m.profile_id=ap.id where ap.organization_id=$1 and ap.id=$2 and ap.status='activated' and m.role='athlete' and m.status='active')`, org, athlete).Scan(&valid); err != nil {
			return err
		}
		if !valid {
			return pgx.ErrNoRows
		}
		_, err := tx.Exec(ctx, `insert into app.finance_settings (organization_id, athlete_profile_id, amount_cents, due_day, updated_by_membership_id) values ($1,$2,$3,$4,$5) on conflict (organization_id, athlete_profile_id) do update set amount_cents=excluded.amount_cents, due_day=excluded.due_day, updated_by_membership_id=excluded.updated_by_membership_id, updated_at=now()`, org, athlete, amount, day, m.ID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `insert into app.finance_settings_history (organization_id, athlete_profile_id, amount_cents, due_day, operator_membership_id) values ($1,$2,$3,$4,$5)`, org, athlete, amount, day, m.ID)
		return err
	})
}

func (s financeService) generate(ctx context.Context, actor auth.AuthenticatedContext, org string, athlete uuid.UUID, competence string, reference time.Time) (financeInvoice, error) {
	var invoice financeInvoice
	if athlete == uuid.Nil {
		return invoice, errFinanceInvalid
	}
	err := s.withActor(ctx, actor, org, true, func(tx pgx.Tx, m authorization.Membership) error {
		var amount int64
		var day int
		err := tx.QueryRow(ctx, `select f.amount_cents,f.due_day from app.finance_settings f join app.athlete_profiles ap on ap.id=f.athlete_profile_id and ap.organization_id=f.organization_id join app.organization_memberships am on am.organization_id=ap.organization_id and am.profile_id=ap.id and am.role='athlete' and am.status='active' where f.organization_id=$1 and f.athlete_profile_id=$2 and ap.status='activated' for share of f`, org, athlete).Scan(&amount, &day)
		if err != nil {
			return err
		}
		due, err := financeDueDate(competence, day, reference)
		if err != nil {
			return err
		}
		err = tx.QueryRow(ctx, `insert into app.finance_charges (organization_id,athlete_profile_id,competence,due_date,amount_cents,created_by_membership_id) values ($1,$2,$3::date,$4::date,$5,$6) returning id`, org, athlete, competence+"-01", due, amount, m.ID).Scan(&invoice.ID)
		if err != nil {
			var e *pgconn.PgError
			if errors.As(err, &e) && e.Code == "23505" {
				return errFinanceDuplicate
			}
			return err
		}
		invoice.AthleteID, invoice.Competence, invoice.DueDate, invoice.AmountCents = athlete, competence, due, amount
		invoice.Status, err = (financeCharge{amountCents: amount, dueDate: due}).status(reference.Format(time.DateOnly), false)
		return err
	})
	return invoice, err
}

var errFinanceDuplicate = errors.New("charge already exists for this athlete and competence")

func (s financeService) pay(ctx context.Context, actor auth.AuthenticatedContext, org string, id uuid.UUID, amount int64, date, method, note string, confirmed bool, reference time.Time) error {
	if id == uuid.Nil {
		return errFinanceInvalid
	}
	if err := validateFinancePayment(amount, date, method, note, confirmed, reference); err != nil {
		return err
	}
	return s.withActor(ctx, actor, org, true, func(tx pgx.Tx, m authorization.Membership) error {
		var expected int64
		if err := tx.QueryRow(ctx, `select amount_cents from app.finance_charges where organization_id=$1 and id=$2`, org, id).Scan(&expected); err != nil {
			return err
		}
		if err := validateFinanceSettlement(expected, amount); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `insert into app.finance_payments (organization_id,charge_id,amount_cents,paid_on,method,note,recorded_by_membership_id) values ($1,$2,$3,$4::date,$5,$6,$7)`, org, id, amount, date, strings.TrimSpace(method), note, m.ID)
		if err != nil {
			var e *pgconn.PgError
			if errors.As(err, &e) && e.Code == "23505" {
				return errFinancePaymentConflict
			}
		}
		return err
	})
}

func (s financeService) list(ctx context.Context, actor auth.AuthenticatedContext, org string, athlete uuid.UUID, owner bool, reference time.Time) ([]financeInvoice, error) {
	items := []financeInvoice{}
	if !owner {
		athlete = actor.ProfileID
	}
	if athlete == uuid.Nil {
		return nil, errFinanceInvalid
	}
	err := s.withActor(ctx, actor, org, owner, func(tx pgx.Tx, m authorization.Membership) error {
		var valid bool
		if err := tx.QueryRow(ctx, `select exists(select 1 from app.athlete_profiles ap join app.organization_memberships m on m.organization_id=ap.organization_id and m.profile_id=ap.id where ap.organization_id=$1 and ap.id=$2 and m.role='athlete' and ((ap.status='activated' and m.status='active') or ($3 and ap.status='archived' and m.status='closed')))`, org, athlete, owner).Scan(&valid); err != nil {
			return err
		}
		if !valid {
			return pgx.ErrNoRows
		}
		rows, err := tx.Query(ctx, `select c.id,c.athlete_profile_id,to_char(c.competence,'YYYY-MM'),to_char(c.due_date,'YYYY-MM-DD'),c.amount_cents,to_char(p.paid_on,'YYYY-MM-DD'),p.recorded_by_membership_id from app.finance_charges c left join app.finance_payments p on p.organization_id=c.organization_id and p.charge_id=c.id where c.organization_id=$1 and c.athlete_profile_id=$2 order by c.competence desc`, org, athlete)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item financeInvoice
			if err := rows.Scan(&item.ID, &item.AthleteID, &item.Competence, &item.DueDate, &item.AmountCents, &item.PaidOn, &item.PaidByMembershipID); err != nil {
				return err
			}
			if !owner {
				item.PaidByMembershipID = nil
			}
			item.Status, err = (financeCharge{amountCents: item.AmountCents, dueDate: item.DueDate}).status(reference.Format(time.DateOnly), item.PaidOn != nil)
			if err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	})
	return items, err
}
