package identity

import (
	"net/http"

	"github.com/ccauepereira/SysAP/apps/api/internal/platform/auth"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/httpserver"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/tenant"
	"github.com/jackc/pgx/v5"
)

// BirthdayHandler reuses the authenticated identity handler's database pool.
func (h *meHandler) BirthdayHandler() http.Handler {
	return http.HandlerFunc(h.serveBirthdays)
}

type birthdayItem struct {
	AthleteID string `json:"athlete_id"`
	Name      string `json:"name"`
	Date      string `json:"date"`
}

func (h *meHandler) serveBirthdays(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	actor, ok := auth.AuthenticatedContextFromContext(r.Context())
	if !ok {
		httpserver.WriteAuthenticationRequired(w, r.Context())
		return
	}
	org, err := tenant.ParseOrganizationHeader(r.Header)
	if err != nil || org != r.PathValue("organization_id") {
		writeJSON(w, http.StatusBadRequest, errorResponse{Error: errorDetail{Code: "invalid_request", Message: "invalid organization context", RequestID: httpserver.RequestIDFromContext(r.Context())}})
		return
	}
	items := make([]birthdayItem, 0)
	admin := &athleteAdminHandler{pool: h.databasePool}
	err = admin.withOwner(r, actor, org, func(tx pgx.Tx) error {
		// Compare month and day against real civil dates, so February 29 has no substitute.
		rows, err := tx.Query(r.Context(), `
			select ap.id::text, ap.display_name, to_char((now() at time zone 'America/Fortaleza')::date + d.day_offset, 'YYYY-MM-DD')
			from generate_series(0, 30) as d(day_offset)
			join app.athlete_profiles ap on ap.organization_id = $1 and ap.status = 'activated'
			  and extract(month from ap.birth_date) = extract(month from ((now() at time zone 'America/Fortaleza')::date + d.day_offset))
			  and extract(day from ap.birth_date) = extract(day from ((now() at time zone 'America/Fortaleza')::date + d.day_offset))
			join app.organization_memberships m on m.organization_id = ap.organization_id
			  and m.profile_id = ap.id and m.role = 'athlete' and m.status = 'active'
			order by d.day_offset, ap.display_name, ap.id`, org)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var item birthdayItem
			if err := rows.Scan(&item.AthleteID, &item.Name, &item.Date); err != nil {
				return err
			}
			items = append(items, item)
		}
		return rows.Err()
	})
	if admin.respond(w, r, err) {
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Items []birthdayItem `json:"items"`
	}{Items: items})
}
