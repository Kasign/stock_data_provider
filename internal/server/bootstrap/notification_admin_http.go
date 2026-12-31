package bootstrap

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	notificationbootstrap "example.com/stock-analysis-flow/internal/notification/bootstrap"
	platformsecurity "example.com/stock-analysis-flow/internal/platform/security"
)

type notificationAdminHTTPHandler struct {
	authenticator ownerSessionRequestAuthenticator
	cookieName    string
	admin         notificationbootstrap.ConfigurationAdmin
}

type notificationChannelSaveRequest struct {
	Configuration notificationbootstrap.ChannelConfigSnapshot `json:"configuration"`
}

type notificationSubscriptionWriteRequest struct {
	SubscriptionID string                                   `json:"subscription_id,omitempty"`
	Status         notificationbootstrap.SubscriptionStatus `json:"status"`
	EventType      string                                   `json:"event_type"`
	Filters        json.RawMessage                          `json:"filters,omitempty"`
	ChannelRef     string                                   `json:"channel_ref"`
	TemplateID     string                                   `json:"template_id"`
	EffectiveAt    *time.Time                               `json:"effective_at,omitempty"`
}

type notificationSubscriptionResponse struct {
	Subscription notificationbootstrap.Subscription `json:"subscription"`
}

type notificationChannelResponse struct {
	Configuration notificationbootstrap.ChannelConfigSnapshot `json:"configuration"`
	Digest        string                                      `json:"digest"`
	Duplicate     bool                                        `json:"duplicate"`
}

func newNotificationAdminHTTPHandler(
	authenticator ownerSessionRequestAuthenticator,
	cookieName string,
	admin notificationbootstrap.ConfigurationAdmin,
) (http.Handler, error) {
	if authenticator == nil || cookieName == "" || admin == nil {
		return nil, errors.New("Notification administration requires Owner Session authentication and Application")
	}
	h := &notificationAdminHTTPHandler{authenticator: authenticator, cookieName: cookieName, admin: admin}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/owner/notification/channels/{channel_ref}", h.getChannel)
	mux.HandleFunc("PUT /api/owner/notification/channels/{channel_ref}", h.saveChannel)
	mux.HandleFunc("POST /api/owner/notification/subscriptions", h.createSubscription)
	mux.HandleFunc("GET /api/owner/notification/subscriptions/{subscription_id}", h.getSubscription)
	mux.HandleFunc("PUT /api/owner/notification/subscriptions/{subscription_id}", h.updateSubscription)
	return mux, nil
}

func (h *notificationAdminHTTPHandler) authenticate(w http.ResponseWriter, r *http.Request) (*http.Request, bool) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if len(r.Header.Values("Authorization")) > 0 {
		status, code, message := http.StatusUnauthorized, "server.session_unauthenticated", "Owner Session authentication is required"
		if hasCookie(r, h.cookieName) {
			status, code, message = http.StatusBadRequest, "server.ambiguous_authentication", "provide Owner Session only"
		}
		writePublicError(w, r, status, publicError{Class: "unauthenticated", Code: code, Message: message})
		return nil, false
	}
	authenticated, cookie, err := h.authenticator.Authenticate(r)
	if err != nil {
		if !writePlatformFault(w, r, err) {
			writePublicError(w, r, http.StatusInternalServerError, publicError{
				Class: "internal", Code: "server.session_authentication_failed", Message: "authentication is unavailable",
			})
		}
		return nil, false
	}
	if authenticated == nil {
		writePublicError(w, r, http.StatusInternalServerError, publicError{
			Class: "internal", Code: "server.session_authentication_failed", Message: "authentication is unavailable",
		})
		return nil, false
	}
	principal, ok := platformsecurity.PrincipalFromContextValue(authenticated.Context())
	if !ok || principal.Kind != platformsecurity.IdentityOwner ||
		principal.AuthMethod != platformsecurity.AuthMethodOwnerSession || principal.Subject != "owner" {
		writePublicError(w, r, http.StatusForbidden, publicError{
			Class: "forbidden", Code: "server.notification_owner_required",
			Message: "Notification administration requires an Owner Session",
		})
		return nil, false
	}
	if cookie != nil {
		http.SetCookie(w, cookie)
	}
	return authenticated, true
}

func (h *notificationAdminHTTPHandler) getChannel(w http.ResponseWriter, r *http.Request) {
	authenticated, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	snapshot, digest, found, err := h.admin.GetChannelConfig(authenticated.Context(), r.PathValue("channel_ref"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	if !found {
		writePublicError(w, r, http.StatusNotFound, publicError{
			Class: "not_found", Code: "server.notification_channel_not_found",
			Message: "Notification channel configuration was not found",
		})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(notificationChannelResponse{
		Configuration: snapshot, Digest: digest,
	})
}

func (h *notificationAdminHTTPHandler) saveChannel(w http.ResponseWriter, r *http.Request) {
	authenticated, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	var input notificationChannelSaveRequest
	if err := decodeOwnerJSON(r, &input); err != nil {
		if writeRequestBodyTooLarge(w, r, err) {
			return
		}
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "server.invalid_notification_channel_config",
			Message: "Notification channel configuration request is invalid",
		})
		return
	}
	channelRef := r.PathValue("channel_ref")
	if input.Configuration.ChannelRef != "" && input.Configuration.ChannelRef != channelRef {
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "server.notification_channel_identity_mismatch",
			Message: "channel_ref in path and configuration must match",
		})
		return
	}
	input.Configuration.ChannelRef = channelRef
	saved, digest, duplicate, err := h.admin.SaveChannelConfig(authenticated.Context(), input.Configuration)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	status := http.StatusOK
	if !duplicate {
		status = http.StatusCreated
	}
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(notificationChannelResponse{
		Configuration: saved, Digest: digest, Duplicate: duplicate,
	})
}

func (h *notificationAdminHTTPHandler) createSubscription(w http.ResponseWriter, r *http.Request) {
	authenticated, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	var input notificationSubscriptionWriteRequest
	if err := decodeOwnerJSON(r, &input); err != nil {
		if writeRequestBodyTooLarge(w, r, err) {
			return
		}
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "server.invalid_notification_subscription",
			Message: "Notification subscription request is invalid",
		})
		return
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	subscriptionID := strings.TrimSpace(input.SubscriptionID)
	if subscriptionID == "" {
		var err error
		subscriptionID, err = notificationbootstrap.NewSubscriptionID()
		if err != nil {
			h.writeError(w, r, err)
			return
		}
	}
	effectiveAt := now
	if input.EffectiveAt != nil {
		if input.EffectiveAt.Location() != time.UTC {
			writePublicError(w, r, http.StatusBadRequest, publicError{Class: "validation", Code: "server.notification_effective_at_must_be_utc", Message: "effective_at must use UTC"})
			return
		}
		effectiveAt = input.EffectiveAt.Truncate(time.Microsecond)
	}
	subscription := notificationbootstrap.Subscription{
		SubscriptionID: subscriptionID, OwnerRef: "owner", Status: input.Status,
		EventType: input.EventType,
		Filters:   append(json.RawMessage(nil), input.Filters...), ChannelRef: input.ChannelRef,
		TemplateID: input.TemplateID, CreatedAt: now, UpdatedAt: now, EffectiveAt: effectiveAt,
	}
	if err := h.admin.CreateSubscription(authenticated.Context(), subscription); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeSubscription(w, http.StatusCreated, subscription)
}

func (h *notificationAdminHTTPHandler) getSubscription(w http.ResponseWriter, r *http.Request) {
	authenticated, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	subscription, found, err := h.admin.GetSubscription(authenticated.Context(), r.PathValue("subscription_id"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	if !found {
		writePublicError(w, r, http.StatusNotFound, publicError{
			Class: "not_found", Code: "server.notification_subscription_not_found",
			Message: "Notification subscription was not found",
		})
		return
	}
	h.writeSubscription(w, http.StatusOK, subscription)
}

func (h *notificationAdminHTTPHandler) updateSubscription(w http.ResponseWriter, r *http.Request) {
	authenticated, ok := h.authenticate(w, r)
	if !ok {
		return
	}
	var input notificationSubscriptionWriteRequest
	if err := decodeOwnerJSON(r, &input); err != nil {
		if writeRequestBodyTooLarge(w, r, err) {
			return
		}
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "server.invalid_notification_subscription",
			Message: "Notification subscription request is invalid",
		})
		return
	}
	current, found, err := h.admin.GetSubscription(authenticated.Context(), r.PathValue("subscription_id"))
	if input.SubscriptionID != "" && input.SubscriptionID != r.PathValue("subscription_id") {
		writePublicError(w, r, http.StatusBadRequest, publicError{Class: "validation", Code: "server.notification_subscription_identity_mismatch", Message: "subscription_id in path and body must match"})
		return
	}
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	if !found {
		writePublicError(w, r, http.StatusNotFound, publicError{
			Class: "not_found", Code: "server.notification_subscription_not_found",
			Message: "Notification subscription was not found",
		})
		return
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	effectiveAt := now
	if input.EffectiveAt != nil {
		if input.EffectiveAt.Location() != time.UTC {
			writePublicError(w, r, http.StatusBadRequest, publicError{Class: "validation", Code: "server.notification_effective_at_must_be_utc", Message: "effective_at must use UTC"})
			return
		}
		effectiveAt = input.EffectiveAt.Truncate(time.Microsecond)
	}
	next := notificationbootstrap.Subscription{
		SubscriptionID: current.SubscriptionID, OwnerRef: current.OwnerRef,
		Status: input.Status, EventType: input.EventType,
		Filters: append(json.RawMessage(nil), input.Filters...), ChannelRef: input.ChannelRef,
		TemplateID: input.TemplateID, CreatedAt: current.CreatedAt, UpdatedAt: now, EffectiveAt: effectiveAt,
	}
	if err := h.admin.UpdateSubscription(authenticated.Context(), next); err != nil {
		h.writeError(w, r, err)
		return
	}
	h.writeSubscription(w, http.StatusOK, next)
}

func (h *notificationAdminHTTPHandler) writeSubscription(w http.ResponseWriter, status int, subscription notificationbootstrap.Subscription) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(notificationSubscriptionResponse{Subscription: subscription})
}

func (h *notificationAdminHTTPHandler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, notificationbootstrap.ErrSubscriptionAlreadyExists):
		writePublicError(w, r, http.StatusConflict, publicError{
			Class: "conflict", Code: "server.notification_subscription_exists",
			Message: "Notification subscription already exists",
		})
	case errors.Is(err, notificationbootstrap.ErrSubscriptionNotFound):
		writePublicError(w, r, http.StatusNotFound, publicError{
			Class: "not_found", Code: "server.notification_subscription_not_found",
			Message: "Notification subscription was not found",
		})
	case errors.Is(err, notificationbootstrap.ErrInvalidChannelConfig), errors.Is(err, notificationbootstrap.ErrInvalidSubscription):
		writePublicError(w, r, http.StatusBadRequest, publicError{
			Class: "validation", Code: "server.invalid_notification_configuration",
			Message: "Notification configuration is invalid",
		})
	default:
		if !writePlatformFault(w, r, err) {
			writePublicError(w, r, http.StatusInternalServerError, publicError{
				Class: "internal", Code: "server.notification_configuration_failed",
				Message: "Notification configuration operation failed",
			})
		}
	}
}
