package client

import (
	"crypto/ecdsa"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common/math"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/signer/core/apitypes"
)

type Config struct {
	Url        string
	PrivateKey string
}

func Run(cfg *Config) error {
	if len(cfg.Url) == 0 {
		return fmt.Errorf("url is required")
	}
	if len(cfg.PrivateKey) == 0 {
		return fmt.Errorf("private key is required")
	}
	privateKey, err := crypto.HexToECDSA(strings.TrimPrefix(cfg.PrivateKey, "0x"))
	if err != nil {
		return fmt.Errorf("failed to parse private key: %w", err)
	}

	// Support GET only for now
	method := "GET"

	// 1. Send request without payment
	req, err := http.NewRequest(method, cfg.Url, nil)
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	client := new(http.Client)
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusPaymentRequired {
		return fmt.Errorf("expected status %d but got %d", http.StatusPaymentRequired, resp.StatusCode)
	}

	// 2. Extract payment request
	rawPaymentRequired := resp.Header.Get("PAYMENT-REQUIRED")
	paymentRequiredBytes, err := base64.StdEncoding.DecodeString(rawPaymentRequired)
	if err != nil {
		return fmt.Errorf("failed to decode PAYMENT-REQUIRED: %w", err)
	}

	fmt.Printf("Received x402 payment required: %s\n", string(paymentRequiredBytes))

	var paymentRequired PaymentRequired
	if err := json.Unmarshal(paymentRequiredBytes, &paymentRequired); err != nil {
		return fmt.Errorf("failed to unmarshal PAYMENT-REQUIRED")
	}

	if len(paymentRequired.Accepts) == 0 {
		return fmt.Errorf("No accepts")
	}
	accept := paymentRequired.Accepts[0]
	chainIdStr := strings.TrimPrefix(accept.Network, "eip155:")
	if chainIdStr != "84532" {
		return fmt.Errorf("only base testnet is available")
	}

	// 3. Build x402 authorization
	from := crypto.PubkeyToAddress(privateKey.PublicKey)
	now := time.Now().Unix()
	nonce, err := randomNonce32()
	if err != nil {
		return fmt.Errorf("failed to generate nonce: %w", err)
	}
	chainIdInt, err := strconv.ParseInt(chainIdStr, 10, 64)
	if err != nil {
		return fmt.Errorf("failed to parse chain ID: %w", err)
	}

	auth := X402Authorization{
		From:        from.Hex(),
		To:          accept.PayTo,
		Value:       accept.Amount,
		ValidAfter:  strconv.FormatInt(now-60, 10),
		ValidBefore: strconv.FormatInt(now+int64(accept.MaxTimeoutSeconds), 10),
		Nonce:       nonce,
	}

	fmt.Printf("x402 Authorization: %+v\n", auth)

	eip3009Data := buildEIP3009TypedData(
		accept.Extra["name"].(string),
		accept.Extra["version"].(string),
		big.NewInt(chainIdInt),
		accept.Asset,
		auth,
	)

	// 4. Sign authorization
	signature, err := signTypedData(privateKey, eip3009Data)
	if err != nil {
		return fmt.Errorf("failed to sign EIP-3009 data: %w", err)
	}

	// 5. Build PAYMENT-SIGNATURE header
	paymentPayload := PaymentPayload{
		X402Version: paymentRequired.X402Version,
		Resource:    *paymentRequired.Resource,
		Accepted:    accept,
		Payload: EIP3009PayloadBody{
			Signature:     signature,
			Authorization: auth,
		},
		Extensions: nil,
	}

	fmt.Printf("Payment Payload: %+v\n", paymentPayload)
	payloadJSON, err := json.Marshal(paymentPayload)
	if err != nil {
		panic(err)
	}

	// Send request with payment signature
	paidReq, err := http.NewRequest("GET", cfg.Url, nil)
	if err != nil {
		return fmt.Errorf("failed to create x402 paying request: %w", err)
	}
	paidReq.Header.Set(
		"PAYMENT-SIGNATURE",
		base64.StdEncoding.EncodeToString(payloadJSON),
	)

	paidRes, err := http.DefaultClient.Do(paidReq)
	if err != nil {
		return fmt.Errorf("failed to send x402 request: %w", err)
	}
	fmt.Printf("paid response status: %s\n", paidRes.Status)
	defer paidRes.Body.Close()

	bodyBytes, err := io.ReadAll(paidRes.Body)
	if err != nil {
		return fmt.Errorf("failed to read response body: %w", err)
	}

	var bodyJson map[string]any
	err = json.Unmarshal(bodyBytes, &bodyJson)
	if err != nil {
		return fmt.Errorf("failed to parse response body: %w", err)
	}

	fmt.Printf("x402 response: %+v\n", bodyJson)

	return nil
}

type PaymentRequired struct {
	X402Version int                  `json:"x402Version"`
	Error       string               `json:"error,omitempty"`
	Resource    *ResourceInfo        `json:"resource,omitempty"`
	Accepts     []PaymentRequirement `json:"accepts"`
	Extensions  map[string]any       `json:"extensions,omitempty"`
}

type ResourceInfo struct {
	URL         string `json:"url"`
	Description string `json:"description,omitempty"`
	MimeType    string `json:"mimeType,omitempty"`
}

type PaymentRequirement struct {
	Scheme            string         `json:"scheme"`
	Network           string         `json:"network"`
	Asset             string         `json:"asset"`
	Amount            string         `json:"amount"`
	PayTo             string         `json:"payTo"`
	MaxTimeoutSeconds int            `json:"maxTimeoutSeconds"`
	Extra             map[string]any `json:"extra,omitempty"`
}

type X402Authorization struct {
	From        string `json:"from"`
	To          string `json:"to"`
	Value       string `json:"value"`
	ValidAfter  string `json:"validAfter"`
	ValidBefore string `json:"validBefore"`
	Nonce       string `json:"nonce"`
}

type EIP3009PayloadBody struct {
	Signature     string            `json:"signature"`
	Authorization X402Authorization `json:"authorization"`
}

type PaymentPayload struct {
	X402Version int                    `json:"x402Version"`
	Resource    ResourceInfo           `json:"resource,omitempty"`
	Accepted    PaymentRequirement     `json:"accepted"`
	Payload     EIP3009PayloadBody     `json:"payload"`
	Extensions  map[string]interface{} `json:"extensions,omitempty"`
}

func randomNonce32() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return "0x" + hex.EncodeToString(b), nil
}

func buildEIP3009TypedData(
	tokenName string,
	tokenVersion string,
	chainID *big.Int,
	tokenAddress string,
	auth X402Authorization,
) apitypes.TypedData {
	return apitypes.TypedData{
		Types: apitypes.Types{
			"EIP712Domain": []apitypes.Type{
				{Name: "name", Type: "string"},
				{Name: "version", Type: "string"},
				{Name: "chainId", Type: "uint256"},
				{Name: "verifyingContract", Type: "address"},
			},
			"TransferWithAuthorization": []apitypes.Type{
				{Name: "from", Type: "address"},
				{Name: "to", Type: "address"},
				{Name: "value", Type: "uint256"},
				{Name: "validAfter", Type: "uint256"},
				{Name: "validBefore", Type: "uint256"},
				{Name: "nonce", Type: "bytes32"},
			},
		},
		PrimaryType: "TransferWithAuthorization",
		Domain: apitypes.TypedDataDomain{
			Name:              tokenName,
			Version:           tokenVersion,
			ChainId:           (*math.HexOrDecimal256)(chainID),
			VerifyingContract: tokenAddress,
		},
		Message: apitypes.TypedDataMessage{
			"from":        auth.From,
			"to":          auth.To,
			"value":       auth.Value,
			"validAfter":  auth.ValidAfter,
			"validBefore": auth.ValidBefore,
			"nonce":       auth.Nonce,
		},
	}
}

func signTypedData(priv *ecdsa.PrivateKey, typedData apitypes.TypedData) (string, error) {
	hash, _, err := apitypes.TypedDataAndHash(typedData)
	if err != nil {
		return "", err
	}

	sig, err := crypto.Sign(hash, priv)
	if err != nil {
		return "", err
	}

	if sig[64] < 27 {
		sig[64] += 27
	}

	return "0x" + hex.EncodeToString(sig), nil
}
