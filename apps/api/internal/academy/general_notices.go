package academy

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ccauepereira/SysAP/apps/api/internal/identity"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/auth"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/authorization"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/database"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/httpserver"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/tenant"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

type generalNotice struct {
	ID        uuid.UUID  `json:"id"`
	GroupID   *uuid.UUID `json:"training_group_id"`
	Title     string     `json:"title"`
	Body      string     `json:"body"`
	Status    string     `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}
type generalNoticeInput struct {
	GroupID *uuid.UUID `json:"training_group_id"`
	Title   string     `json:"title"`
	Body    string     `json:"body"`
	Status  string     `json:"status"`
}

var errGeneralNoticeInvalid = errors.New("invalid general notice")

func validateGeneralNotice(in *generalNoticeInput) error {
	in.Title = strings.TrimSpace(in.Title)
	in.Body = strings.TrimSpace(in.Body)
	if !utf8.ValidString(in.Title) || !utf8.ValidString(in.Body) || utf8.RuneCountInString(in.Title) < 1 || utf8.RuneCountInString(in.Title) > 120 || utf8.RuneCountInString(in.Body) < 1 || utf8.RuneCountInString(in.Body) > 4000 || (in.GroupID != nil && *in.GroupID == uuid.Nil) {
		return errGeneralNoticeInvalid
	}
	if in.Status != "draft" && in.Status != "published" && in.Status != "archived" {
		return errGeneralNoticeInvalid
	}
	return nil
}

type generalNoticesHandler struct {
	pool    *database.Pool
	athlete bool
}

// NewGeneralNoticesAdminHandler handles collection GET/POST and item PUT.
func NewGeneralNoticesAdminHandler(pool *database.Pool) http.Handler {
	return &generalNoticesHandler{pool: pool}
}

// NewGeneralNoticesAthleteHandler exposes only the authenticated athlete's notices.
func NewGeneralNoticesAthleteHandler(pool *database.Pool) http.Handler {
	return &generalNoticesHandler{pool: pool, athlete: true}
}

func (h *generalNoticesHandler) withActor(ctx context.Context, actor auth.AuthenticatedContext, org string, fn func(pgx.Tx) error) error {
	id := database.AuthenticatedContext{SubjectID: pgtype.UUID{Bytes: actor.SubjectID, Valid: true}, SessionID: pgtype.UUID{Bytes: actor.SessionID, Valid: true}}
	return authorization.WithMembershipContext(ctx, h.pool, id, org, actor.ProfileID.String(), func(tx pgx.Tx, m authorization.Membership) error {
		if h.athlete {
			if m.Role != authorization.RoleAthlete {
				return errAccessDenied
			}
			var active bool
			if err := tx.QueryRow(ctx, `select exists(select 1 from app.athlete_profiles where id=$1 and organization_id=$2 and status='activated')`, actor.ProfileID, org).Scan(&active); err != nil {
				return err
			}
			if !active {
				return errAccessDenied
			}
		} else {
			if m.Role != authorization.RoleOwner {
				return errAccessDenied
			}
			if err := identity.RequireAdministrativeAAL2(ctx, tx, actor, string(m.Role)); err != nil {
				return errAccessDenied
			}
		}
		var active bool
		if err := tx.QueryRow(ctx, `select status='active' from app.organizations where id=$1`, org).Scan(&active); err != nil {
			return err
		}
		if !active {
			return errAccessDenied
		}
		return fn(tx)
	})
}

func (h *generalNoticesHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	actor, ok := auth.AuthenticatedContextFromContext(r.Context())
	if !ok {
		httpserver.WriteAuthenticationRequired(w, r.Context())
		return
	}
	org, err := tenant.ParseOrganizationHeader(r.Header)
	if err != nil || (!h.athlete && org != r.PathValue("organization_id")) {
		writeError(w, r, 400, "invalid_request", "invalid organization context")
		return
	}
	noticeID := r.PathValue("notice_id")
	if r.Method == http.MethodGet && noticeID == "" {
		items := []generalNotice{}
		err = h.withActor(r.Context(), actor, org, func(tx pgx.Tx) error {
			rows, e := tx.Query(r.Context(), `select id,training_group_id,title,body,status,created_at,updated_at from app.general_notices where organization_id=$1 order by updated_at desc,id`, org)
			if e != nil {
				return e
			}
			defer rows.Close()
			for rows.Next() {
				var n generalNotice
				if e = rows.Scan(&n.ID, &n.GroupID, &n.Title, &n.Body, &n.Status, &n.CreatedAt, &n.UpdatedAt); e != nil {
					return e
				}
				items = append(items, n)
			}
			return rows.Err()
		})
		if err != nil {
			generalNoticeError(w, r, err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Items []generalNotice `json:"items"`
		}{items})
		return
	}
	if h.athlete || !((r.Method == http.MethodPost && noticeID == "") || (r.Method == http.MethodPut && noticeID != "")) {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var id uuid.UUID
	if noticeID != "" {
		id, err = uuid.Parse(noticeID)
		if err != nil || id == uuid.Nil {
			writeError(w, r, 400, "invalid_request", "invalid notice id")
			return
		}
	}
	r.Body = http.MaxBytesReader(w, r.Body, 20000)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	var in generalNoticeInput
	if dec.Decode(&in) != nil || dec.Decode(&struct{}{}) != io.EOF || validateGeneralNotice(&in) != nil || (r.Method == http.MethodPost && in.Status != "draft") {
		writeError(w, r, 400, "invalid_request", "invalid notice")
		return
	}
	var n generalNotice
	err = h.withActor(r.Context(), actor, org, func(tx pgx.Tx) error {
		if in.GroupID != nil {
			var exists bool
			if e := tx.QueryRow(r.Context(), `select exists(select 1 from app.training_groups where organization_id=$1 and id=$2 and (status='active' or $3='archived'))`, org, in.GroupID, in.Status).Scan(&exists); e != nil {
				return e
			}
			if !exists {
				return errGeneralNoticeInvalid
			}
		}
		var row pgx.Row
		if r.Method == http.MethodPost {
			row = tx.QueryRow(r.Context(), `insert into app.general_notices(organization_id,training_group_id,title,body,status,changed_by_profile_id) values($1,$2,$3,$4,$5,$6) returning id,training_group_id,title,body,status,created_at,updated_at`, org, in.GroupID, in.Title, in.Body, in.Status, actor.ProfileID)
		} else {
			row = tx.QueryRow(r.Context(), `update app.general_notices set training_group_id=$3,title=$4,body=$5,status=$6,changed_by_profile_id=$7,updated_at=now() where organization_id=$1 and id=$2 and status <> 'archived' and ($6 <> 'draft' or status='draft') returning id,training_group_id,title,body,status,created_at,updated_at`, org, id, in.GroupID, in.Title, in.Body, in.Status, actor.ProfileID)
		}
		return row.Scan(&n.ID, &n.GroupID, &n.Title, &n.Body, &n.Status, &n.CreatedAt, &n.UpdatedAt)
	})
	if err != nil {
		generalNoticeError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodPost {
		w.WriteHeader(http.StatusCreated)
	}
	_ = json.NewEncoder(w).Encode(n)
}
func generalNoticeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, errAccessDenied), errors.Is(err, authorization.ErrUnauthorized):
		writeError(w, r, 403, "access_denied", "access denied")
	case errors.Is(err, errGeneralNoticeInvalid):
		writeError(w, r, 400, "invalid_request", "invalid notice")
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, r, 404, "not_found", "notice not found or transition unavailable")
	default:
		writeError(w, r, 503, "service_unavailable", "service unavailable")
	}
}
