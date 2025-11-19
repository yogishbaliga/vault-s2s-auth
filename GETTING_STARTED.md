# Getting Started with Vault Service-to-Service Authentication

This guide will walk you through setting up and testing the service-to-service authentication system using HashiCorp Vault.

## Prerequisites

1. **HCP Vault Account**: Sign up for a free HashiCorp Cloud Platform account at https://cloud.hashicorp.com/
2. **Vault CLI**: Install the Vault CLI tool
3. **Docker & Docker Compose**: For running the example services
4. **curl & jq**: For testing the APIs

## Quick Start (5 minutes)

### Step 1: Create HCP Vault Cluster

1. Go to https://cloud.hashicorp.com/
2. Create a new HCP Vault cluster (free tier available)
3. Note down your cluster URL and admin token

### Step 2: Configure Vault

```bash
# Export your Vault credentials
export VAULT_ADDR="https://your-vault-cluster.vault.hashicorp.cloud:8200"
export VAULT_TOKEN="your-admin-token"

# Run the setup script
./setup/vault-setup.sh
```

This script will:
- Configure authentication methods
- Create policies for different service types
- Set up AppRole credentials
- Display the Role IDs and Secret IDs you'll need

### Step 3: Configure Environment

```bash
# Copy the environment template
cp .env.template .env

# Edit .env with the credentials from step 2
nano .env
```

Fill in the values from the vault-setup.sh output:
```bash
VAULT_ADDR=https://your-vault-cluster.vault.hashicorp.cloud:8200
TOKEN_SERVICE_ROLE_ID=your-token-service-role-id
TOKEN_SERVICE_SECRET_ID=your-token-service-secret-id
USER_SERVICE_ROLE_ID=your-user-service-role-id
USER_SERVICE_SECRET_ID=your-user-service-secret-id
ORDER_SERVICE_ROLE_ID=your-order-service-role-id
ORDER_SERVICE_SECRET_ID=your-order-service-secret-id
```

### Step 4: Start Services

```bash
./scripts/start-services.sh
```

This will start all services using Docker Compose and show their health status.

### Step 5: Test the System

```bash
# Run integration tests
./test/test-flow.sh

# Run load tests (optional)
./test/load-test.sh
```

## Architecture Overview

The system consists of:

1. **Token Service** (Port 8080): Generates service-to-service tokens
2. **Token Manager** (Port 8081): Handles token revocation and management
3. **User Service** (Port 8083): Example client service
4. **Order Service** (Port 8082): Example server service

## How It Works

```
┌─────────────┐    ┌─────────────┐    ┌─────────────┐
│User Service │────│ HCP Vault   │────│Order Service│
│(Client)     │    │             │    │(Server)     │
└─────────────┘    └─────────────┘    └─────────────┘
```

1. **Client Authentication**: User Service authenticates to Vault using AppRole
2. **Token Request**: Client requests token for specific server service
3. **Token Generation**: Token Service generates and stores token metadata
4. **API Call**: Client includes token in API call to server
5. **Token Verification**: Server validates token with Vault
6. **Response**: Server processes request and responds

## API Examples

### Generate Token
```bash
curl -X POST http://localhost:8080/tokens/generate \
  -H "Content-Type: application/json" \
  -d '{
    "client_service": "user-service",
    "server_service": "order-service",
    "ttl": "1h"
  }'
```

### Use Token
```bash
curl -X GET http://localhost:8082/orders \
  -H "Authorization: Bearer YOUR_TOKEN" \
  -H "X-Client-Service: user-service"
```

### Revoke Token
```bash
curl -X POST http://localhost:8081/tokens/revoke \
  -H "Content-Type: application/json" \
  -d '{
    "token": "YOUR_TOKEN"
  }'
```

## Security Features

✅ **Service Identity**: Each service has unique AppRole credentials
✅ **Scoped Access**: Tokens are specific to client/server pairs
✅ **Token Expiration**: Configurable TTL with automatic cleanup
✅ **Revocation**: Immediate token invalidation
✅ **Audit Logging**: Full audit trail in Vault
✅ **Encrypted Storage**: All tokens encrypted at rest

## Troubleshooting

### Services Not Starting
```bash
# Check logs
docker-compose logs token-service

# Check Vault connectivity
curl -H "X-Vault-Token: $VAULT_TOKEN" $VAULT_ADDR/v1/sys/health
```

### Authentication Failures
```bash
# Verify Vault credentials
vault auth -method=userpass username=admin

# Check AppRole configuration
vault read auth/approle/role/user-service
```

### Token Issues
```bash
# Check token status
vault token lookup YOUR_TOKEN

# List active tokens
curl http://localhost:8081/tokens/active
```

## Production Considerations

1. **High Availability**: Deploy multiple instances of each service
2. **Secret Management**: Use proper secret management for AppRole credentials
3. **Monitoring**: Add metrics and alerting for token operations
4. **Rate Limiting**: Implement rate limiting for token generation
5. **Token Rotation**: Implement automatic token rotation policies

## Next Steps

1. Integrate with your existing services using the client/server libraries
2. Customize policies for your specific service architecture
3. Add monitoring and alerting
4. Implement automated secret rotation
5. Consider AWS Secrets Manager integration for additional secret storage