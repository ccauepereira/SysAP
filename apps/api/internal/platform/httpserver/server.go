package httpserver

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"
)

const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 10 * time.Second
	writeTimeout      = 10 * time.Second
	idleTimeout       = 60 * time.Second
	maxHeaderBytes    = 1 << 20
)

type DatabaseChecker interface {
	Ping(context.Context) error
}

type handler struct {
	databasePingTimeout time.Duration
	database            DatabaseChecker
	logger              *slog.Logger
}

func New(
	database DatabaseChecker,
	logger *slog.Logger,
	databasePingTimeout time.Duration,
	authMiddleware func(http.Handler) http.Handler,
	meHandler http.Handler,
	invitationHandler http.Handler,
	activationHandler http.Handler,
	loginHandler http.Handler,
	sessionHandler http.Handler,
	additionalHandlers ...http.Handler,
) http.Handler {
	return newHandler(database, logger, databasePingTimeout, authMiddleware, meHandler, invitationHandler, activationHandler, loginHandler, sessionHandler, newRequestID, additionalHandlers...)
}

func newHandler(
	database DatabaseChecker,
	logger *slog.Logger,
	databasePingTimeout time.Duration,
	authMiddleware func(http.Handler) http.Handler,
	meHandler http.Handler,
	invitationHandler http.Handler,
	activationHandler http.Handler,
	loginHandler http.Handler,
	sessionHandler http.Handler,
	generateRequestID requestIDGenerator,
	additionalHandlers ...http.Handler,
) http.Handler {
	handler := &handler{
		database:            database,
		logger:              logger,
		databasePingTimeout: databasePingTimeout,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", handler.health)
	mux.HandleFunc("GET /readyz", handler.readiness)
	var mfaHandler, recoveryHandler, trainingGroupHandler, trainingSessionsHandler, athleteSessionsHandler, athleteAdminHandler, athleteNoticesHandler, generalNoticesAdminHandler, generalNoticesAthleteHandler http.Handler
	var financeSettingsHandler, financeChargesHandler, financePaymentHandler, athleteFinanceHandler http.Handler
	var attendanceOpenHandler, attendanceAdminHandler, attendanceAthleteHandler, evaluationsAdminHandler, evaluationsAthleteHandler http.Handler
	var guardianHandler http.Handler
	if len(additionalHandlers) > 0 {
		mfaHandler = additionalHandlers[0]
	}
	if len(additionalHandlers) > 1 {
		recoveryHandler = additionalHandlers[1]
	}
	if len(additionalHandlers) > 2 {
		trainingGroupHandler = additionalHandlers[2]
	}
	if len(additionalHandlers) > 3 {
		trainingSessionsHandler = additionalHandlers[3]
	}
	if len(additionalHandlers) > 4 {
		athleteSessionsHandler = additionalHandlers[4]
	}
	if len(additionalHandlers) > 5 {
		athleteAdminHandler = additionalHandlers[5]
	}
	if len(additionalHandlers) > 6 {
		athleteNoticesHandler = additionalHandlers[6]
	}
	if len(additionalHandlers) > 7 {
		generalNoticesAdminHandler = additionalHandlers[7]
	}
	if len(additionalHandlers) > 8 {
		generalNoticesAthleteHandler = additionalHandlers[8]
	}
	if len(additionalHandlers) > 9 {
		financeSettingsHandler = additionalHandlers[9]
	}
	if len(additionalHandlers) > 10 {
		financeChargesHandler = additionalHandlers[10]
	}
	if len(additionalHandlers) > 11 {
		financePaymentHandler = additionalHandlers[11]
	}
	if len(additionalHandlers) > 12 {
		athleteFinanceHandler = additionalHandlers[12]
	}
	if len(additionalHandlers) > 13 {
		attendanceOpenHandler = additionalHandlers[13]
	}
	if len(additionalHandlers) > 14 {
		attendanceAdminHandler = additionalHandlers[14]
	}
	if len(additionalHandlers) > 15 {
		attendanceAthleteHandler = additionalHandlers[15]
	}
	if len(additionalHandlers) > 16 {
		evaluationsAdminHandler = additionalHandlers[16]
	}
	if len(additionalHandlers) > 17 {
		evaluationsAthleteHandler = additionalHandlers[17]
	}
	if len(additionalHandlers) > 18 {
		guardianHandler = additionalHandlers[18]
	}
	if activationHandler != nil {
		mux.Handle("POST /v1/activation/start", activationHandler)
		mux.Handle("POST /v1/activation/verify", activationHandler)
		mux.Handle("POST /v1/activation/verify-sms", activationHandler)
		mux.Handle("POST /v1/activation/manual/verify", activationHandler)
		mux.Handle("POST /v1/activation/email/start", activationHandler)
		mux.Handle("POST /v1/activation/email/verify", activationHandler)
		mux.Handle("POST /v1/activation/complete", activationHandler)
	}
	if loginHandler != nil {
		mux.Handle("POST /v1/auth/login", loginHandler)
	}
	if sessionHandler != nil {
		mux.Handle("POST /v1/auth/refresh", sessionHandler)
	}
	if recoveryHandler != nil {
		mux.Handle("POST /v1/auth/password-recovery/start", recoveryHandler)
		mux.Handle("POST /v1/auth/password-recovery/verify", recoveryHandler)
		mux.Handle("POST /v1/auth/password-recovery/manual/verify", recoveryHandler)
		mux.Handle("POST /v1/auth/password-recovery/complete", recoveryHandler)
	}
	if guardianHandler != nil {
		mux.Handle("POST /v1/guardian-activation/verify", guardianHandler)
		mux.Handle("POST /v1/guardian-activation/complete", guardianHandler)
	}

	if authMiddleware != nil {
		if meHandler != nil {
			mux.Handle("GET /v1/me", authMiddleware(meHandler))
			mux.Handle("GET /v1/me/athlete", authMiddleware(meHandler))
			if birthdays, ok := meHandler.(interface{ BirthdayHandler() http.Handler }); ok {
				mux.Handle("GET /v1/organizations/{organization_id}/birthdays", authMiddleware(birthdays.BirthdayHandler()))
			}
		}
		if athleteSessionsHandler != nil {
			mux.Handle("GET /v1/me/athlete/training-sessions", authMiddleware(athleteSessionsHandler))
		}
		if athleteNoticesHandler != nil {
			mux.Handle("GET /v1/me/athlete/training-notices", authMiddleware(athleteNoticesHandler))
		}
		if generalNoticesAthleteHandler != nil {
			mux.Handle("GET /v1/me/athlete/general-notices", authMiddleware(generalNoticesAthleteHandler))
		}
		if generalNoticesAdminHandler != nil {
			mux.Handle("GET /v1/organizations/{organization_id}/general-notices", authMiddleware(generalNoticesAdminHandler))
			mux.Handle("POST /v1/organizations/{organization_id}/general-notices", authMiddleware(generalNoticesAdminHandler))
			mux.Handle("PUT /v1/organizations/{organization_id}/general-notices/{notice_id}", authMiddleware(generalNoticesAdminHandler))
		}
		if financeSettingsHandler != nil {
			mux.Handle("PUT /v1/organizations/{organization_id}/athletes/{athlete_id}/finance/settings", authMiddleware(financeSettingsHandler))
		}
		if financeChargesHandler != nil {
			mux.Handle("GET /v1/organizations/{organization_id}/athletes/{athlete_id}/finance/charges", authMiddleware(financeChargesHandler))
			mux.Handle("POST /v1/organizations/{organization_id}/athletes/{athlete_id}/finance/charges", authMiddleware(financeChargesHandler))
		}
		if financePaymentHandler != nil {
			mux.Handle("POST /v1/organizations/{organization_id}/finance/charges/{charge_id}/payment", authMiddleware(financePaymentHandler))
		}
		if athleteFinanceHandler != nil {
			mux.Handle("GET /v1/me/athlete/finance/charges", authMiddleware(athleteFinanceHandler))
		}
		if attendanceOpenHandler != nil {
			mux.Handle("POST /v1/organizations/{organization_id}/attendance/open", authMiddleware(attendanceOpenHandler))
		}
		if attendanceAdminHandler != nil {
			mux.Handle("GET /v1/organizations/{organization_id}/attendance", authMiddleware(attendanceAdminHandler))
			mux.Handle("POST /v1/organizations/{organization_id}/attendance", authMiddleware(attendanceAdminHandler))
		}
		if attendanceAthleteHandler != nil {
			mux.Handle("GET /v1/me/athlete/attendance", authMiddleware(attendanceAthleteHandler))
		}
		if evaluationsAdminHandler != nil {
			mux.Handle("POST /v1/organizations/{organization_id}/evaluations", authMiddleware(evaluationsAdminHandler))
			mux.Handle("GET /v1/organizations/{organization_id}/evaluations/{evaluation_id}", authMiddleware(evaluationsAdminHandler))
			mux.Handle("PUT /v1/organizations/{organization_id}/evaluations/{evaluation_id}", authMiddleware(evaluationsAdminHandler))
		}
		if evaluationsAthleteHandler != nil {
			mux.Handle("GET /v1/me/athlete/evaluations", authMiddleware(evaluationsAthleteHandler))
			mux.Handle("GET /v1/me/athlete/evaluations/{evaluation_id}", authMiddleware(evaluationsAthleteHandler))
		}
		if guardianHandler != nil {
			mux.Handle("GET /v1/me/guardian/athletes", authMiddleware(guardianHandler))
			mux.Handle("GET /v1/organizations/{organization_id}/guardians", authMiddleware(guardianHandler))
			mux.Handle("POST /v1/organizations/{organization_id}/guardian-invitations/{invitation_id}/manual-activation", authMiddleware(guardianHandler))
		}
		if athleteAdminHandler != nil {
			mux.Handle("GET /v1/organizations/{organization_id}/athletes/{athlete_profile_id}", authMiddleware(athleteAdminHandler))
			mux.Handle("PATCH /v1/organizations/{organization_id}/athletes/{athlete_profile_id}", authMiddleware(athleteAdminHandler))
			mux.Handle("DELETE /v1/organizations/{organization_id}/athletes/{athlete_profile_id}", authMiddleware(athleteAdminHandler))
		}
		if invitationHandler != nil {
			mux.Handle("POST /v1/organizations/{organization_id}/athlete-invitations", authMiddleware(invitationHandler))
			mux.Handle("GET /v1/organizations/{organization_id}/athlete-invitations", authMiddleware(invitationHandler))
			mux.Handle("GET /v1/athlete-invitations/{invitation_id}", authMiddleware(invitationHandler))
			mux.Handle("POST /v1/athlete-invitations/{invitation_id}/resend", authMiddleware(invitationHandler))
			mux.Handle("PATCH /v1/athlete-invitations/{invitation_id}/contact", authMiddleware(invitationHandler))
		}
		if activationHandler != nil {
			mux.Handle("POST /v1/organizations/{organization_id}/athlete-invitations/{invitation_id}/manual-activation", authMiddleware(activationHandler))
		}
		if recoveryHandler != nil {
			mux.Handle("POST /v1/organizations/{organization_id}/athletes/{athlete_profile_id}/manual-recovery", authMiddleware(recoveryHandler))
			mux.Handle("POST /v1/organizations/{organization_id}/guardians/{guardian_profile_id}/manual-recovery", authMiddleware(recoveryHandler))
		}
		if trainingGroupHandler != nil {
			mux.Handle("GET /v1/organizations/{organization_id}/training-groups", authMiddleware(trainingGroupHandler))
			mux.Handle("POST /v1/organizations/{organization_id}/training-groups", authMiddleware(trainingGroupHandler))
			mux.Handle("GET /v1/organizations/{organization_id}/training-groups/{training_group_id}/athletes", authMiddleware(trainingGroupHandler))
			mux.Handle("PATCH /v1/organizations/{organization_id}/training-groups/{training_group_id}", authMiddleware(trainingGroupHandler))
			mux.Handle("DELETE /v1/organizations/{organization_id}/training-groups/{training_group_id}", authMiddleware(trainingGroupHandler))
		}
		if trainingSessionsHandler != nil {
			mux.Handle("GET /v1/organizations/{organization_id}/training-sessions", authMiddleware(trainingSessionsHandler))
			mux.Handle("POST /v1/organizations/{organization_id}/training-sessions", authMiddleware(trainingSessionsHandler))
			mux.Handle("PATCH /v1/organizations/{organization_id}/training-sessions/{session_id}", authMiddleware(trainingSessionsHandler))
			mux.Handle("PATCH /v1/organizations/{organization_id}/training-groups/{training_group_id}/sessions/{session_date}", authMiddleware(trainingSessionsHandler))
		}
		if sessionHandler != nil {
			mux.Handle("POST /v1/auth/logout", authMiddleware(sessionHandler))
			mux.Handle("POST /v1/auth/logout-all", authMiddleware(sessionHandler))
		}
		if mfaHandler != nil {
			mux.Handle("GET /v1/auth/mfa", authMiddleware(mfaHandler))
			mux.Handle("POST /v1/auth/mfa/enroll", authMiddleware(mfaHandler))
			mux.Handle("POST /v1/auth/mfa/challenge", authMiddleware(mfaHandler))
			mux.Handle("POST /v1/auth/mfa/verify", authMiddleware(mfaHandler))
		}
	} else {
		notAuthFunc := func(w http.ResponseWriter, r *http.Request) {
			WriteAuthenticationRequired(w, r.Context())
		}
		mux.HandleFunc("GET /v1/me", notAuthFunc)
		mux.HandleFunc("GET /v1/me/athlete", notAuthFunc)
		mux.HandleFunc("GET /v1/organizations/{organization_id}/birthdays", notAuthFunc)
		mux.HandleFunc("GET /v1/me/athlete/training-sessions", notAuthFunc)
		mux.HandleFunc("GET /v1/me/athlete/training-notices", notAuthFunc)
		mux.HandleFunc("GET /v1/me/athlete/general-notices", notAuthFunc)
		mux.HandleFunc("GET /v1/organizations/{organization_id}/general-notices", notAuthFunc)
		mux.HandleFunc("POST /v1/organizations/{organization_id}/general-notices", notAuthFunc)
		mux.HandleFunc("PUT /v1/organizations/{organization_id}/general-notices/{notice_id}", notAuthFunc)
		mux.HandleFunc("PUT /v1/organizations/{organization_id}/athletes/{athlete_id}/finance/settings", notAuthFunc)
		mux.HandleFunc("GET /v1/organizations/{organization_id}/athletes/{athlete_id}/finance/charges", notAuthFunc)
		mux.HandleFunc("POST /v1/organizations/{organization_id}/athletes/{athlete_id}/finance/charges", notAuthFunc)
		mux.HandleFunc("POST /v1/organizations/{organization_id}/finance/charges/{charge_id}/payment", notAuthFunc)
		mux.HandleFunc("GET /v1/me/athlete/finance/charges", notAuthFunc)
		mux.HandleFunc("POST /v1/organizations/{organization_id}/attendance/open", notAuthFunc)
		mux.HandleFunc("GET /v1/organizations/{organization_id}/attendance", notAuthFunc)
		mux.HandleFunc("POST /v1/organizations/{organization_id}/attendance", notAuthFunc)
		mux.HandleFunc("GET /v1/me/athlete/attendance", notAuthFunc)
		mux.HandleFunc("POST /v1/organizations/{organization_id}/evaluations", notAuthFunc)
		mux.HandleFunc("GET /v1/organizations/{organization_id}/evaluations/{evaluation_id}", notAuthFunc)
		mux.HandleFunc("PUT /v1/organizations/{organization_id}/evaluations/{evaluation_id}", notAuthFunc)
		mux.HandleFunc("GET /v1/me/athlete/evaluations", notAuthFunc)
		mux.HandleFunc("GET /v1/me/athlete/evaluations/{evaluation_id}", notAuthFunc)
		mux.HandleFunc("GET /v1/organizations/{organization_id}/athletes/{athlete_profile_id}", notAuthFunc)
		mux.HandleFunc("PATCH /v1/organizations/{organization_id}/athletes/{athlete_profile_id}", notAuthFunc)
		mux.HandleFunc("DELETE /v1/organizations/{organization_id}/athletes/{athlete_profile_id}", notAuthFunc)
		mux.HandleFunc("GET /v1/organizations/{organization_id}/training-groups", notAuthFunc)
		mux.HandleFunc("POST /v1/organizations/{organization_id}/training-groups", notAuthFunc)
		mux.HandleFunc("GET /v1/organizations/{organization_id}/training-groups/{training_group_id}/athletes", notAuthFunc)
		mux.HandleFunc("PATCH /v1/organizations/{organization_id}/training-groups/{training_group_id}", notAuthFunc)
		mux.HandleFunc("DELETE /v1/organizations/{organization_id}/training-groups/{training_group_id}", notAuthFunc)
		mux.HandleFunc("GET /v1/organizations/{organization_id}/training-sessions", notAuthFunc)
		mux.HandleFunc("POST /v1/organizations/{organization_id}/training-sessions", notAuthFunc)
		mux.HandleFunc("PATCH /v1/organizations/{organization_id}/training-groups/{training_group_id}/sessions/{session_date}", notAuthFunc)
		mux.HandleFunc("POST /v1/organizations/{organization_id}/athlete-invitations", notAuthFunc)
		mux.HandleFunc("GET /v1/organizations/{organization_id}/athlete-invitations", notAuthFunc)
		mux.HandleFunc("POST /v1/organizations/{organization_id}/athlete-invitations/{invitation_id}/manual-activation", notAuthFunc)
		mux.HandleFunc("POST /v1/organizations/{organization_id}/athletes/{athlete_profile_id}/manual-recovery", notAuthFunc)
		mux.HandleFunc("POST /v1/organizations/{organization_id}/guardians/{guardian_profile_id}/manual-recovery", notAuthFunc)
		mux.HandleFunc("GET /v1/athlete-invitations/{invitation_id}", notAuthFunc)
		mux.HandleFunc("POST /v1/athlete-invitations/{invitation_id}/resend", notAuthFunc)
		mux.HandleFunc("PATCH /v1/athlete-invitations/{invitation_id}/contact", notAuthFunc)
		mux.HandleFunc("POST /v1/auth/logout", notAuthFunc)
		mux.HandleFunc("POST /v1/auth/logout-all", notAuthFunc)
		mux.HandleFunc("GET /v1/auth/mfa", notAuthFunc)
		mux.HandleFunc("POST /v1/auth/mfa/enroll", notAuthFunc)
		mux.HandleFunc("POST /v1/auth/mfa/challenge", notAuthFunc)
		mux.HandleFunc("POST /v1/auth/mfa/verify", notAuthFunc)
	}

	return withRequestContext(logRequests(mux, logger), generateRequestID)
}

func NewServer(address string, handler http.Handler) *http.Server {
	return &http.Server{
		Addr:              address,
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
		MaxHeaderBytes:    maxHeaderBytes,
	}
}

func (h *handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, healthResponse{
		Status:  "ok",
		Service: "sysap-api",
	})
}

func (h *handler) readiness(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), h.databasePingTimeout)
	defer cancel()

	if err := h.database.Ping(ctx); err != nil {
		h.logger.WarnContext(r.Context(), "database readiness check failed",
			"request_id", requestIDFromContext(r.Context()),
			"dependency", "database",
		)
		writeJSON(w, http.StatusServiceUnavailable, errorResponse{
			Error: errorDetail{
				Code:      "service_not_ready",
				Message:   "service is not ready",
				RequestID: requestIDFromContext(r.Context()),
			},
		})
		return
	}

	writeJSON(w, http.StatusOK, readinessResponse{
		Status:  "ready",
		Service: "sysap-api",
		Checks: checksResponse{
			Database: "up",
		},
	})
}

func writeJSON(w http.ResponseWriter, status int, response any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(response)
}

// WriteAuthenticationRequired is the sole reusable representation of an
// authentication failure. Its input is a request context rather than an error
// so callers cannot accidentally disclose verifier or database details.
func WriteAuthenticationRequired(w http.ResponseWriter, ctx context.Context) {
	w.Header().Set("WWW-Authenticate", "Bearer")
	writeJSON(w, http.StatusUnauthorized, errorResponse{
		Error: errorDetail{
			Code:      "authentication_required",
			Message:   "authentication is required",
			RequestID: requestIDFromContext(ctx),
		},
	})
}

type healthResponse struct {
	Status  string `json:"status"`
	Service string `json:"service"`
}

type readinessResponse struct {
	Status  string         `json:"status"`
	Service string         `json:"service"`
	Checks  checksResponse `json:"checks"`
}

type checksResponse struct {
	Database string `json:"database"`
}

type errorResponse struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	RequestID string `json:"request_id"`
}
