package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTelegramOK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/bottoken/sendMessage" {
			t.Fatalf("ruta %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":42}}`))
	}))
	defer srv.Close()

	tg := NuevoTelegram(srv.URL, "token", "99", srv.Client())
	id, err := tg.Enviar(context.Background(), "hola")
	if err != nil {
		t.Fatal(err)
	}
	if id != 42 {
		t.Fatalf("message_id = %d", id)
	}
}

func TestTelegramTemporalYPermanente(t *testing.T) {
	modo := "429"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if modo == "429" {
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"ok":false,"description":"Too Many Requests","parameters":{"retry_after":2}}`))
			return
		}
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"ok":false,"description":"Unauthorized"}`))
	}))
	defer srv.Close()

	tg := NuevoTelegram(srv.URL, "token", "99", srv.Client())
	_, err := tg.Enviar(context.Background(), "hola")
	var temp *ErrorTemporal
	if !errors.As(err, &temp) || temp.Espera.Seconds() != 2 {
		t.Fatalf("se esperaba error temporal, se obtuvo %v", err)
	}

	modo = "401"
	_, err = tg.Enviar(context.Background(), "hola")
	var perm *ErrorPermanente
	if !errors.As(err, &perm) {
		t.Fatalf("se esperaba error permanente, se obtuvo %v", err)
	}
}
