package academy

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/ccauepereira/SysAP/apps/api/internal/platform/auth"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/authorization"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/database"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/httpserver"
	"github.com/ccauepereira/SysAP/apps/api/internal/platform/tenant"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// These handlers require the existing authentication middleware and routes with
// organization_id, athlete_id and charge_id path values as appropriate.
func NewFinanceSettingsHandler(pool *database.Pool) http.Handler {
	return &financeHandler{service: financeService{pool}, action: "settings"}
}
func NewFinanceChargesHandler(pool *database.Pool) http.Handler {
	return &financeHandler{service: financeService{pool}, action: "charges"}
}
func NewFinancePaymentHandler(pool *database.Pool) http.Handler {
	return &financeHandler{service: financeService{pool}, action: "payment"}
}
func NewAthleteFinanceHandler(pool *database.Pool) http.Handler {
	return &financeHandler{service: financeService{pool}, action: "self"}
}

type financeHandler struct {
	service financeService
	action  string
}

func (h *financeHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json")
	actor, ok := auth.AuthenticatedContextFromContext(r.Context())
	if !ok {
		httpserver.WriteAuthenticationRequired(w, r.Context())
		return
	}
	org, err := tenant.ParseOrganizationHeader(r.Header)
	if err != nil || (h.action != "self" && org != r.PathValue("organization_id")) {
		writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid organization context")
		return
	}
	loc, err := time.LoadLocation("America/Fortaleza")
	if err != nil {
		writeError(w, r, http.StatusServiceUnavailable, "finance_unavailable", "civil time unavailable")
		return
	}
	reference := time.Now().In(loc)
	var athlete uuid.UUID
	if h.action == "settings" || h.action == "charges" {
		athlete, err = uuid.Parse(r.PathValue("athlete_id"))
		if err != nil || athlete == uuid.Nil {
			writeError(w, r, http.StatusBadRequest, "invalid_request", "invalid athlete identifier")
			return
		}
	}
	switch {
	case h.action == "settings" && r.Method == http.MethodPut:
		var req struct {
			AmountCents *int64 `json:"amount_cents"`
			DueDay      *int   `json:"due_day"`
		}
		if !financeDecode(w, r, &req) || req.AmountCents == nil || req.DueDay == nil {
			financeWriteError(w, r, errFinanceInvalid)
			return
		}
		err = h.service.configure(r.Context(), actor, org, athlete, *req.AmountCents, *req.DueDay)
		if err != nil {
			financeWriteError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case h.action == "charges" && r.Method == http.MethodPost:
		var req struct {
			Competence string `json:"competence"`
		}
		if !financeDecode(w, r, &req) {
			financeWriteError(w, r, errFinanceInvalid)
			return
		}
		item, err := h.service.generate(r.Context(), actor, org, athlete, req.Competence, reference)
		if err != nil {
			financeWriteError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(item)
	case h.action == "charges" && r.Method == http.MethodGet:
		items, err := h.service.list(r.Context(), actor, org, athlete, true, reference)
		if err != nil {
			financeWriteError(w, r, err)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
	case h.action == "self" && r.Method == http.MethodGet:
		items, err := h.service.list(r.Context(), actor, org, uuid.Nil, false, reference)
		if err != nil {
			financeWriteError(w, r, err)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
	case h.action == "payment" && r.Method == http.MethodPost:
		id, err := uuid.Parse(r.PathValue("charge_id"))
		if err != nil || id == uuid.Nil {
			financeWriteError(w, r, errFinanceInvalid)
			return
		}
		var req struct {
			AmountCents *int64 `json:"amount_cents"`
			PaidOn      string `json:"paid_on"`
			Method      string `json:"method"`
			Note        string `json:"note"`
			Confirmed   bool   `json:"confirmed"`
		}
		if !financeDecode(w, r, &req) || req.AmountCents == nil {
			financeWriteError(w, r, errFinanceInvalid)
			return
		}
		err = h.service.pay(r.Context(), actor, org, id, *req.AmountCents, req.PaidOn, req.Method, req.Note, req.Confirmed, reference)
		if err != nil {
			financeWriteError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func financeDecode(w http.ResponseWriter, r *http.Request, dest any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	d.DisallowUnknownFields()
	return d.Decode(dest) == nil && d.Decode(&struct{}{}) == io.EOF
}

func financeWriteError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, authorization.ErrUnauthorized):
		writeError(w, r, http.StatusForbidden, "access_denied", "access denied")
	case errors.Is(err, pgx.ErrNoRows):
		writeError(w, r, http.StatusNotFound, "resource_not_found", "resource not found")
	case errors.Is(err, errFinanceDuePolicy):
		writeError(w, r, http.StatusUnprocessableEntity, "due_date_policy_pending", "due day must be between 1 and 28; policy for other days is pending")
	case errors.Is(err, errFinanceFuture):
		writeError(w, r, http.StatusUnprocessableEntity, "future_charge_policy_pending", "future charges are pending a product policy")
	case errors.Is(err, errFinanceRetroactive):
		writeError(w, r, http.StatusUnprocessableEntity, "retroactive_charge_policy_pending", "retroactive charges require an approved effective-date policy")
	case errors.Is(err, errFinancePaymentFuture):
		writeError(w, r, http.StatusUnprocessableEntity, "payment_date_in_future", "payment date cannot be in the future")
	case errors.Is(err, errFinanceInvalid):
		writeError(w, r, http.StatusUnprocessableEntity, "validation_failed", "invalid finance input")
	case errors.Is(err, errFinanceDuplicate):
		writeError(w, r, http.StatusConflict, "charge_exists", "charge already exists")
	case errors.Is(err, errFinancePaymentConflict):
		writeError(w, r, http.StatusConflict, "payment_conflict", "payment must be integral and not previously recorded")
	default:
		writeError(w, r, http.StatusInternalServerError, "finance_unavailable", "finance operation failed")
	}
}
