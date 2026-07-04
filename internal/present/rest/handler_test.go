package rest

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/labstack/echo/v4"

	"github.com/concrnt/webpush-relay/internal/usecase"
)

type fakeAPNsSender struct{ err error }

func (f *fakeAPNsSender) Send(ctx context.Context, env usecase.Environment, deviceToken string, msg usecase.Message) error {
	return f.err
}

type fakeFCMSender struct{ err error }

func (f *fakeFCMSender) Send(ctx context.Context, registrationToken string, msg usecase.Message) error {
	return f.err
}

func newTestServer(apns usecase.APNsSender, fcm usecase.FCMSender) *echo.Echo {
	e := echo.New()
	h := NewHandler(usecase.NewRelayUsecase(apns, fcm))
	h.RegisterRoutes(e)
	return e
}

func doRequest(e *echo.Echo, method, path string, headers map[string]string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, req)
	return rec
}

func TestHandleAPNs_Success(t *testing.T) {
	e := newTestServer(&fakeAPNsSender{}, nil)
	rec := doRequest(e, http.MethodPost, "/apns/production/deadbeef",
		map[string]string{"Content-Encoding": "aes128gcm"}, []byte("encrypted"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleAPNs_UnknownEnvironment(t *testing.T) {
	e := newTestServer(&fakeAPNsSender{}, nil)
	rec := doRequest(e, http.MethodPost, "/apns/staging/deadbeef",
		map[string]string{"Content-Encoding": "aes128gcm"}, []byte("encrypted"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHandleAPNs_DevelopmentAliasesToSandbox(t *testing.T) {
	e := newTestServer(&fakeAPNsSender{}, nil)
	rec := doRequest(e, http.MethodPost, "/apns/development/deadbeef",
		map[string]string{"Content-Encoding": "aes128gcm"}, []byte("encrypted"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201", rec.Code)
	}
}

func TestHandleAPNs_UnsupportedEncoding(t *testing.T) {
	e := newTestServer(&fakeAPNsSender{}, nil)
	rec := doRequest(e, http.MethodPost, "/apns/production/deadbeef",
		map[string]string{"Content-Encoding": "aesgcm"}, []byte("encrypted"))
	if rec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("status = %d, want 415", rec.Code)
	}
}

func TestHandleAPNs_EmptyBody(t *testing.T) {
	e := newTestServer(&fakeAPNsSender{}, nil)
	rec := doRequest(e, http.MethodPost, "/apns/production/deadbeef",
		map[string]string{"Content-Encoding": "aes128gcm"}, []byte{})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestHandleAPNs_NotConfigured(t *testing.T) {
	e := newTestServer(nil, nil)
	rec := doRequest(e, http.MethodPost, "/apns/production/deadbeef",
		map[string]string{"Content-Encoding": "aes128gcm"}, []byte("encrypted"))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
}

func TestHandleAPNs_Unregistered(t *testing.T) {
	e := newTestServer(&fakeAPNsSender{err: usecase.ErrUnregistered}, nil)
	rec := doRequest(e, http.MethodPost, "/apns/production/deadbeef",
		map[string]string{"Content-Encoding": "aes128gcm"}, []byte("encrypted"))
	if rec.Code != http.StatusGone {
		t.Fatalf("status = %d, want 410", rec.Code)
	}
}

func TestHandleAPNs_PayloadTooLarge(t *testing.T) {
	e := newTestServer(&fakeAPNsSender{err: usecase.ErrPayloadTooLarge}, nil)
	rec := doRequest(e, http.MethodPost, "/apns/production/deadbeef",
		map[string]string{"Content-Encoding": "aes128gcm"}, []byte("encrypted"))
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", rec.Code)
	}
}

func TestHandleFCM_Success(t *testing.T) {
	e := newTestServer(nil, &fakeFCMSender{})
	rec := doRequest(e, http.MethodPost, "/fcm/reg-token",
		map[string]string{"Content-Encoding": "aes128gcm"}, []byte("encrypted"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want 201; body=%s", rec.Code, rec.Body.String())
	}
}

func TestHandleFCM_Unregistered(t *testing.T) {
	e := newTestServer(nil, &fakeFCMSender{err: usecase.ErrUnregistered})
	rec := doRequest(e, http.MethodPost, "/fcm/reg-token",
		map[string]string{"Content-Encoding": "aes128gcm"}, []byte("encrypted"))
	if rec.Code != http.StatusGone {
		t.Fatalf("status = %d, want 410", rec.Code)
	}
}

func TestHandleFCM_UpstreamErrorMapsToBadGateway(t *testing.T) {
	e := newTestServer(nil, &fakeFCMSender{err: usecase.ErrUpstream})
	rec := doRequest(e, http.MethodPost, "/fcm/reg-token",
		map[string]string{"Content-Encoding": "aes128gcm"}, []byte("encrypted"))
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", rec.Code)
	}
}

func TestHandleHealth(t *testing.T) {
	e := newTestServer(nil, nil)
	rec := doRequest(e, http.MethodGet, "/health", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}
