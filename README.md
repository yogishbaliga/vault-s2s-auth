# Service-to-Service Authentication with HashiCorp Vault

This proof-of-concept demonstrates secure service-to-service authentication using HashiCorp Cloud Platform (HCP) Vault.

## Architecture Overview

```
┌─────────────┐    ┌─────────────┐    ┌─────────────┐
│   Client    │────│  HCP Vault  │────│   Server    │
│  Service A  │    │             │    │  Service B  │
└─────────────┘    └─────────────┘    └─────────────┘
      │                    │   Authenticate     │
      │                    │   with AppRole     │
      │ 1. Authenticate    │◄───────────────────│
      │    with AppRole    │                    │
      ├────────────────────►                    │
      │                    │                    │
      │ 2. Get Token       │                    │
      │    for Service B   │                    │
      │◄────────────────────                    │
      │                    │                    │
      │ 3. Make API call   │                    │
      │    with Token      │                    │
      ├─────────────────────────────────────────►
      │                    │                    │
      │                    │ 4. Verify Token    │
      │                    │◄───────────────────|
      │                    │                    │
      │ 5. API Response    │                    │
      │◄────────────────────────────────────────┤
```

## Components

1. **HCP Vault Cluster**: Centralized token management and policy enforcement
2. **Token Generation Service**: Handles token creation for service pairs
3. **Client Service**: Authenticates and obtains tokens for server communication
4. **Server Service**: Validates incoming tokens
5. **Token Manager**: Handles revocation and lifecycle management

## Prerequisites

1. HCP Vault cluster (free tier available)
2. Go 1.19+ for the example services
3. Vault CLI tool

## Quick Start

1. Set up HCP Vault cluster (see `setup/`)
2. Configure authentication policies (`vault-config/`)
3. Run the token generation service (`token-service/`)
4. Test with example services (`examples/`)

## Security Features

- ✅ Service identity-based token generation
- ✅ Scoped token access (clients only get their tokens)
- ✅ Server-side token verification
- ✅ Token revocation and lifecycle management
- ✅ Secure storage with encryption at rest
- ✅ Audit logging for all operations
