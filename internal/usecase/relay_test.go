package usecase

import (
	"context"
	"errors"
	"testing"
)

type fakeAPNsSender struct {
	err error
}

func (f *fakeAPNsSender) Send(ctx context.Context, env Environment, deviceToken string, msg Message) error {
	return f.err
}

type fakeFCMSender struct {
	err error
}

func (f *fakeFCMSender) Send(ctx context.Context, registrationToken string, msg Message) error {
	return f.err
}

func TestRelayAPNs_NotConfigured(t *testing.T) {
	u := NewRelayUsecase(nil, &fakeFCMSender{})
	err := u.RelayAPNs(context.Background(), EnvironmentProduction, "token", Message{})
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured, got %v", err)
	}
}

func TestRelayFCM_NotConfigured(t *testing.T) {
	u := NewRelayUsecase(&fakeAPNsSender{}, nil)
	err := u.RelayFCM(context.Background(), "token", Message{})
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("expected ErrNotConfigured, got %v", err)
	}
}

func TestRelayAPNs_Delegates(t *testing.T) {
	sentinel := errors.New("boom")
	u := NewRelayUsecase(&fakeAPNsSender{err: sentinel}, nil)
	err := u.RelayAPNs(context.Background(), EnvironmentProduction, "token", Message{})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}
}

func TestRelayFCM_Delegates(t *testing.T) {
	sentinel := errors.New("boom")
	u := NewRelayUsecase(nil, &fakeFCMSender{err: sentinel})
	err := u.RelayFCM(context.Background(), "token", Message{})
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel error, got %v", err)
	}
}
