# go-x402-client-example

This repository is a small Go example for calling an x402-protected endpoint.

## Overview

- `server`: placeholder command for a future server implementation
- `client`: sends a request, reads the `402 Payment Required` response, signs the payment payload, and retries the request with `PAYMENT-SIGNATURE`

## Requirements

- Go 1.25.6 or later
- A target x402 endpoint
- A wallet private key in hex format

## Project Structure

- `main.go`: CLI entrypoint
- `internal/client`: x402 client flow
- `internal/server`: server skeleton

## Usage

Run the client:

```bash
go run . client -url [URL] -private-key [YOUR_PRIVATE_KEY]
```

Run the server placeholder:

```bash
go run . server
```

## Notes

- The client currently supports `GET` requests only.
- The client currently expects Base Sepolia (`eip155:84532`).
- The `server` command is not implemented yet.
