# go-x402-client-example

This repository is a small Go example of the x402 payment flow on both sides:

- `server`: exposes a paid endpoint, returns `402 Payment Required`, verifies the submitted payment with the facilitator, settles it, and then returns premium JSON data
- `client`: calls an x402-protected endpoint, reads the `PAYMENT-REQUIRED` header, signs the payment payload, and retries the request with `PAYMENT-SIGNATURE`

## Overview

The server currently exposes one protected endpoint:

- `GET /api/weather`

The flow is:

1. A client sends `GET /api/weather` without payment.
2. The server responds with `402 Payment Required` and a base64-encoded `PAYMENT-REQUIRED` header.
3. The client builds an EIP-3009 authorization for Base Sepolia USDC and sends it back in `PAYMENT-SIGNATURE`.
4. The server verifies and settles the payment through `https://x402.org/facilitator`.
5. If settlement succeeds, the server returns `200 OK` with premium JSON data and a `PAYMENT-RESPONSE` header.

## Requirements

- Go `1.25.6` or later
- A wallet private key in hex format for the client
- A recipient address for the server `-pay-to` option
- Network access to `https://x402.org/facilitator`

## Project Structure

- `main.go`: CLI entrypoint for `server` and `client`
- `internal/server`: x402-protected HTTP server example
- `internal/client`: x402 client flow and EIP-3009 signing

## Usage

Start the server:

```bash
go run . server -pay-to 0xYourRecipientAddress
```

Optional flags:

- `-port`: listen port for the server, default `8000`

Example:

```bash
go run . server -pay-to 0xYourRecipientAddress -port 8000
```

Without a payment header, the endpoint returns `402 Payment Required`:

```bash
curl -i http://localhost:8000/api/weather
```

Run the client against the local server:

```bash
go run . client -url http://localhost:8000/api/weather -private-key 0xYourPrivateKey
```

## Payment Details

- Scheme: `exact`
- Network: `eip155:84532` (Base Sepolia)
- Asset: USDC on Base Sepolia, `0x833589fcd6edb6e08f4c7c32d4f71b54bda02913`
- Amount: `1000` base units (`0.001 USDC`)
- Transfer method: `eip3009`

## Current Limitations

- The client supports `GET` requests only.
- The client currently accepts only `eip155:84532`.
- The server exposes only one protected route: `GET /api/weather`.
- The server expects `PAYMENT-SIGNATURE` to be base64-encoded JSON.
