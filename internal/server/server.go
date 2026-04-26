package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	x402Version = 2

	timeout = 120

	amount = 1000 // 0.001 USDC

	// Base Sepolia
	baseSepoliaId   = "eip155:84532"
	usdcBaseSepolia = "0x833589fcd6edb6e08f4c7c32d4f71b54bda02913"

	// Facilitator
	defaultFacilitatorURL = "https://x402.org/facilitator"

	// Header Title
	headerPaymentRequired  = "PAYMENT-REQUIRED"
	headerPaymentSignature = "PAYMENT-SIGNATURE"
	headerPaymentResponse  = "PAYMENT-RESPONSE"
)

type Config struct {
	PayTo string
	Port  string
}

func Run(cfg *Config) error {
	if cfg.PayTo == "" {
		return fmt.Errorf("pay-to is required")
	}
	if cfg.Port == "" {
		return fmt.Errorf("base-url is required")
	}

	mux := http.NewServeMux()

	mux.HandleFunc("/api/weather", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]any{
				"error": "method not allowed",
			})
			return
		}

		requirement := buildPaymentRequirement(fmt.Sprintf("http://localhost:%s", cfg.Port), "/api/weather", cfg.PayTo)

		paymentHeader := strings.TrimSpace(r.Header.Get(headerPaymentSignature))
		if paymentHeader == "" {
			send402(w, requirement, "PAYMENT-SIGNATURE header is required")
			return
		}

		paymentPayload, err := decodePaymentHeader(paymentHeader)
		if err != nil {
			requirement.Error = "invalid PAYMENT-SIGNATURE header: " + err.Error()
			send402(w, requirement, requirement.Error)
			return
		}

		if err := verifyPayment(paymentPayload, requirement); err != nil {
			fmt.Printf("failed to verify payment: %v", err)
			requirement.Error = err.Error()
			send402(w, requirement, requirement.Error)
			return
		}

		settleRaw, err := settlePayment(paymentPayload, requirement)
		if err != nil {
			fmt.Printf("failed to settle payment: %v", err)
			requirement.Error = err.Error()
			send402(w, requirement, requirement.Error)
			return
		}

		w.Header().Set(headerPaymentResponse, base64.StdEncoding.EncodeToString(settleRaw))
		writeJSON(w, http.StatusOK, map[string]any{
			"message": "paid premium data",
			"data": map[string]any{
				"answer": "This response was released after x402 verification and settlement.",
				"time":   time.Now().UTC().Format(time.RFC3339),
			},
		})
	})

	fmt.Printf("listening on :%s\n", cfg.Port)

	return http.ListenAndServe(fmt.Sprintf(":%s", cfg.Port), mux)
}

func writeJSON(w http.ResponseWriter, status int, v any) error {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	return json.NewEncoder(w).Encode(v)
}

func buildPaymentRequirement(baseUrl, path, payTo string) PaymentRequired {
	resourceURL := strings.TrimRight(baseUrl, "/") + path

	return PaymentRequired{
		X402Version: x402Version,
		Resource: Resource{
			URL:         resourceURL,
			Description: "Access to premium JSON data",
			MimeType:    "application/json",
		},
		Accepts: []Accept{
			{
				Scheme:            "exact",
				Network:           baseSepoliaId,
				Amount:            fmt.Sprintf("%d", amount),
				Asset:             usdcBaseSepolia,
				PayTo:             payTo,
				MaxTimeoutSeconds: timeout,
				Extra: map[string]any{
					"assetTransferMethod": "eip3009",
					"name":                "USDC",
					"version":             "2",
				},
			},
		},
	}
}

func send402(w http.ResponseWriter, req PaymentRequired, msg string) {
	req.Error = msg

	b, err := json.Marshal(req)
	if err == nil {
		w.Header().Set(headerPaymentRequired, base64.StdEncoding.EncodeToString(b))
	}

	writeJSON(w, http.StatusPaymentRequired, req)
}

func decodePaymentHeader(value string) (json.RawMessage, error) {
	decoded, err := base64.StdEncoding.DecodeString(value)
	if err == nil && json.Valid(decoded) {
		return json.RawMessage(decoded), nil
	}

	return nil, errors.New("not valid base64 JSON or raw JSON")
}

func verifyPayment(paymentPayload json.RawMessage, requirement PaymentRequired) error {
	body := FacilitatorRequest{
		X402Version:         2,
		PaymentPayload:      paymentPayload,
		PaymentRequirements: requirement.Accepts[0],
	}

	raw, status, err := sendPostWithJson(defaultFacilitatorURL+"/verify", body)
	if err != nil {
		return fmt.Errorf("facilitator verify failed: %w", err)
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("facilitator verify returned HTTP %d: %s", status, string(raw))
	}

	var vr VerifyResponse
	if err := json.Unmarshal(raw, &vr); err != nil {
		return fmt.Errorf("invalid verify response JSON: %w; body=%s", err, string(raw))
	}

	if !vr.Valid {
		reason := vr.InvalidReason
		if reason == "" {
			reason = vr.Error
		}
		if reason == "" {
			reason = string(raw)
		}
		return fmt.Errorf("payment verification rejected: %s", reason)
	}

	return nil
}

func settlePayment(paymentPayload json.RawMessage, requirement PaymentRequired) ([]byte, error) {
	body := FacilitatorRequest{
		X402Version:         2,
		PaymentPayload:      paymentPayload,
		PaymentRequirements: requirement.Accepts[0],
	}

	raw, status, err := sendPostWithJson(defaultFacilitatorURL+"/settle", body)
	if err != nil {
		return nil, fmt.Errorf("facilitator settle failed: %w", err)
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("facilitator settle returned HTTP %d: %s", status, string(raw))
	}

	var sr SettleResponse
	if err := json.Unmarshal(raw, &sr); err != nil {
		return nil, fmt.Errorf("invalid settle response JSON: %w; body=%s", err, string(raw))
	}

	if sr.Error != "" || sr.ErrorReason != "" {
		return nil, fmt.Errorf("settlement rejected: %s %s", sr.Error, sr.ErrorReason)
	}

	return raw, nil
}

func sendPostWithJson(url string, payload any) ([]byte, int, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}

	fmt.Printf("sending body = %s\n", string(b))

	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{
		Timeout: 20 * time.Second,
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, resp.StatusCode, err
	}

	return raw, resp.StatusCode, nil
}

type PaymentRequired struct {
	X402Version uint     `json:"x402Version"`
	Resource    Resource `json:"resource"`
	Accepts     []Accept `json:"accepts"`
	Error       string   `json:"error,omitempty"`
}

type Resource struct {
	URL         string `json:"url"`
	Description string `json:"description"`
	MimeType    string `json:"mimeType"`
}

type Accept struct {
	Scheme            string         `json:"scheme"`
	Network           string         `json:"network"`
	Amount            string         `json:"amount"`
	Asset             string         `json:"asset"`
	PayTo             string         `json:"payTo"`
	MaxTimeoutSeconds int            `json:"maxTimeoutSeconds"`
	Extra             map[string]any `json:"extra,omitempty"`
}

type FacilitatorRequest struct {
	X402Version         uint            `json:"x402Version"`
	PaymentPayload      json.RawMessage `json:"paymentPayload"`
	PaymentRequirements Accept          `json:"paymentRequirements"`
}

type VerifyResponse struct {
	Valid         bool   `json:"isValid"`
	InvalidReason string `json:"invalidReason,omitempty"`
	Error         string `json:"error,omitempty"`
}

type SettleResponse struct {
	Success     bool            `json:"success,omitempty"`
	Transaction string          `json:"transaction,omitempty"`
	TxHash      string          `json:"txHash,omitempty"`
	Error       string          `json:"error,omitempty"`
	ErrorReason string          `json:"errorReason,omitempty"`
	Raw         json.RawMessage `json:"-"`
}
