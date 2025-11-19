# Service-to-Service Authentication with Local Vault

This guide shows how to run the complete service-to-service authentication system using a local Vault instance via Docker, instead of HashiCorp Cloud Platform.

## Quick Start (2 minutes)

### Prerequisites
- Docker & Docker Compose
- curl & jq for testing

### Step 1: Start Everything
```bash
./scripts/start-local.sh
```

This single command will:
- Start a local Vault server in development mode
- Configure all authentication policies and roles
- Start all services (token service, token manager, example services)
- Display service status and endpoints

### Step 2: Test the System
```bash
# Set environment for testing
export VAULT_ADDR="http://localhost:8200"
export VAULT_TOKEN="myroot"

# Run the integration test
./test/test-flow-local.sh
```

### That's it! 🎉

## What Just Happened?

The `start-local.sh` script automatically:

1. **Started Local Vault**: Development mode with root token `myroot`
2. **Configured Authentication**: AppRole method with service-specific roles
3. **Created Policies**: Fine-grained access control for different service types
4. **Generated Credentials**: Role IDs and Secret IDs for each service
5. **Started Services**: Token service, manager, and example applications

## Service Endpoints

| Service | Port | Purpose |
|---------|------|---------|
| Vault UI | 8200 | Web interface (token: `myroot`) |
| Token Service | 8080 | Generate service tokens |
| Token Manager | 8081 | Revoke and manage tokens |
| Order Service | 8082 | Example server service |
| User Service | 8083 | Example client service |

## Example API Calls

### Generate a Token
```bash
curl -X POST http://localhost:8080/tokens/generate \
  -H "Content-Type: application/json" \
  -d '{
    "client_service": "user-service",
    "server_service": "order-service",
    "ttl": "1h"
  }' | jq '.'
```

### Use the Token
```bash
# Extract token from previous response
TOKEN="your-token-here"

curl -X GET http://localhost:8082/orders \
  -H "Authorization: Bearer $TOKEN" \
  -H "X-Client-Service: user-service" | jq '.'
```

### Service-to-Service Call
```bash
# User service calls order service automatically
curl -X POST http://localhost:8083/users \
  -H "Content-Type: application/json" \
  -d '{
    "name": "John Doe",
    "email": "john@example.com"
  }' | jq '.'
```

### Revoke a Token
```bash
curl -X POST http://localhost:8081/tokens/revoke \
  -H "Content-Type: application/json" \
  -d '{
    "token": "'$TOKEN'"
  }' | jq '.'
```

## Explore the Vault UI

Visit http://localhost:8200/ui with token `myroot` to:
- View service authentication roles
- Inspect the `service-tokens` KV store
- Monitor audit logs
- Manage policies

## Architecture

```
┌──────────────┐    ┌──────────────┐    ┌──────────────┐
│ User Service │────│ Local Vault  │────│Order Service │
│   (Client)   │    │(Dev Mode)    │    │  (Server)    │
└──────────────┘    └──────────────┘    └──────────────┘
        │                    │                    │
        │                    │                    │
   ┌──────────┐         ┌──────────┐         ┌──────────┐
   │  Token   │         │  Token   │         │ Docker   │
   │ Service  │         │ Manager  │         │Containers│
   └──────────┘         └──────────┘         └──────────┘
```

## Development Features

### Live Configuration Changes
```bash
# Connect to vault directly
export VAULT_ADDR="http://localhost:8200"
export VAULT_TOKEN="myroot"

# Add new service
vault write auth/approle/role/new-service \
    token_policies="client-service" \
    token_ttl=1h \
    token_max_ttl=4h

# Create custom policy
vault policy write custom-policy - <<EOF
path "service-tokens/data/custom-service/*" {
  capabilities = ["read", "create", "update"]
}
EOF
```

### Debugging
```bash
# View logs
docker-compose -f docker-compose.local.yml logs -f token-service

# Check vault status
vault status

# List active tokens
curl http://localhost:8081/tokens/active | jq '.'
```

## Stop Services
```bash
docker-compose -f docker-compose.local.yml down
```

## Security Notes

⚠️ **Development Mode Only**: This setup uses Vault in development mode which:
- Stores data in memory (lost on restart)
- Uses a predictable root token
- Has relaxed security settings

For production, use a properly configured Vault cluster with:
- Persistent storage
- TLS encryption
- Proper unsealing process
- Rotation of root credentials

## Advantages of Local Setup

✅ **No Sign-up Required**: Run entirely on your machine
✅ **Fast Iteration**: Instant restarts and configuration changes
✅ **Offline Development**: No internet dependency
✅ **Full Control**: Complete access to all Vault features
✅ **Easy Debugging**: Direct access to logs and state

This setup is perfect for:
- Learning and experimentation
- Development and testing
- Proof of concept demonstrations
- CI/CD pipelines