package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ErrorTemporal se puede reintentar (red, 429, 5xx).
type ErrorTemporal struct {
	Mensaje string
	Espera  time.Duration
}

func (e *ErrorTemporal) Error() string { return e.Mensaje }

// ErrorPermanente no se arregla reintentando (400, 401, 403).
type ErrorPermanente struct{ Mensaje string }

func (e *ErrorPermanente) Error() string { return e.Mensaje }

// Telegram llama a sendMessage de la Bot API.
type Telegram struct {
	url    string
	chatID string
	http   *http.Client
}

// NuevoTelegram arma la URL del bot. token y chatID vienen del entorno.
func NuevoTelegram(apiURL, token, chatID string, cliente *http.Client) *Telegram {
	if cliente == nil {
		cliente = &http.Client{Timeout: 10 * time.Second}
	}
	return &Telegram{
		url:    strings.TrimRight(apiURL, "/") + "/bot" + token + "/sendMessage",
		chatID: chatID,
		http:   cliente,
	}
}

// Enviar publica un texto en el grupo. No usa parse_mode: un "<" del chat no rompe el envío.
func (t *Telegram) Enviar(ctx context.Context, texto string) (int64, error) {
	if len([]rune(texto)) > 4096 {
		texto = string([]rune(texto)[:4095]) + "…"
	}
	cuerpo, err := json.Marshal(map[string]string{"chat_id": t.chatID, "text": texto})
	if err != nil {
		return 0, &ErrorPermanente{Mensaje: err.Error()}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.url, bytes.NewReader(cuerpo))
	if err != nil {
		return 0, &ErrorPermanente{Mensaje: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := t.http.Do(req)
	if err != nil {
		return 0, &ErrorTemporal{Mensaje: "error de red: " + err.Error()}
	}
	defer resp.Body.Close()
	datos, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))

	var parsed struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
		Parameters  struct {
			RetryAfter int `json:"retry_after"`
		} `json:"parameters"`
		Result struct {
			MessageID int64 `json:"message_id"`
		} `json:"result"`
	}
	_ = json.Unmarshal(datos, &parsed)
	if parsed.Description == "" {
		parsed.Description = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusOK && parsed.OK {
		return parsed.Result.MessageID, nil
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		espera := time.Duration(parsed.Parameters.RetryAfter) * time.Second
		return 0, &ErrorTemporal{Mensaje: parsed.Description, Espera: espera}
	}
	return 0, &ErrorPermanente{Mensaje: parsed.Description}
}
