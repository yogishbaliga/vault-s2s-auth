#!/bin/bash

# HCP Vault Setup Script
# This script configures authentication methods, policies, and roles for service-to-service authentication

set -e

# Check if required environment variables are set
if [[ -z "$VAULT_ADDR" || -z "$VAULT_TOKEN" ]]; then
    echo "Error: Please set VAULT_ADDR and VAULT_TOKEN environment variables"
    echo "Example:"
    echo "export VAULT_ADDR='https://your-vault-cluster.vault.hashicorp.cloud:8200'"
    echo "export VAULT_TOKEN='your-admin-token'"
    exit 1
fi

echo "Setting up Vault for Service-to-Service Authentication..."

# Enable AppRole authentication method
echo "Enabling AppRole auth method..."
vault auth enable approle || echo "AppRole already enabled"

# Enable KV secrets engine for storing service tokens
echo "Enabling KV secrets engine..."
vault secrets enable -path=service-tokens kv-v2 || echo "KV engine already enabled"

# Create policy for token generation service (admin access)
echo "Creating token-generator policy..."
vault policy write token-generator - <<EOF
# Allow managing service tokens
path "service-tokens/*" {
  capabilities = ["create", "read", "update", "delete", "list"]
}

# Allow creating tokens for other services
path "auth/token/create" {
  capabilities = ["create", "update"]
}

# Allow revoking tokens
path "auth/token/revoke" {
  capabilities = ["update"]
}

# Allow lookup token information
path "auth/token/lookup" {
  capabilities = ["update"]
}

# Allow renewing tokens
path "auth/token/renew" {
  capabilities = ["update"]
}
EOF

# Create policy for client services (read their own tokens)
echo "Creating client-service policy template..."
vault policy write client-service - <<EOF
# Allow reading only own service tokens
path "service-tokens/data/{{identity.entity.aliases.AUTH_MOUNT_ACCESSOR.metadata.role_name}}/*" {
  capabilities = ["read"]
}

# Allow token lookup for validation
path "auth/token/lookup-self" {
  capabilities = ["read"]
}
EOF

# Create policy for server services (verify all tokens)
echo "Creating server-service policy..."
vault policy write server-service - <<EOF
# Allow reading all service tokens for verification
path "service-tokens/data/*" {
  capabilities = ["read"]
}

# Allow token lookup for verification
path "auth/token/lookup" {
  capabilities = ["update"]
}

# Allow token validation
path "auth/token/lookup-self" {
  capabilities = ["read"]
}
EOF

# Create AppRole for token generation service
echo "Creating AppRole for token-generator..."
vault write auth/approle/role/token-generator \
    token_policies="token-generator" \
    token_ttl=1h \
    token_max_ttl=4h

# Create AppRole for client services (template)
echo "Creating AppRole for client-service-template..."
vault write auth/approle/role/client-service-template \
    token_policies="client-service" \
    token_ttl=1h \
    token_max_ttl=4h

# Create AppRole for server services
echo "Creating AppRole for server-service..."
vault write auth/approle/role/server-service \
    token_policies="server-service" \
    token_ttl=1h \
    token_max_ttl=4h

# Get credentials for token generator service
echo ""
echo "=========================================="
echo "TOKEN GENERATOR SERVICE CREDENTIALS:"
echo "=========================================="
ROLE_ID=$(vault read -field=role_id auth/approle/role/token-generator/role-id)
SECRET_ID=$(vault write -field=secret_id -f auth/approle/role/token-generator/secret-id)
echo "Role ID: $ROLE_ID"
echo "Secret ID: $SECRET_ID"

# Get credentials for server service
echo ""
echo "=========================================="
echo "SERVER SERVICE CREDENTIALS:"
echo "=========================================="
SERVER_ROLE_ID=$(vault read -field=role_id auth/approle/role/server-service/role-id)
SERVER_SECRET_ID=$(vault write -field=secret_id -f auth/approle/role/server-service/secret-id)
echo "Role ID: $SERVER_ROLE_ID"
echo "Secret ID: $SERVER_SECRET_ID"

# Create example client service roles
echo ""
echo "Creating example client service roles..."

for service in "user-service" "order-service" "payment-service"; do
    echo "Creating role for $service..."
    vault write auth/approle/role/$service \
        token_policies="client-service" \
        token_ttl=1h \
        token_max_ttl=4h

    ROLE_ID=$(vault read -field=role_id auth/approle/role/$service/role-id)
    SECRET_ID=$(vault write -field=secret_id -f auth/approle/role/$service/secret-id)

    echo "=========================================="
    echo "$service CREDENTIALS:"
    echo "=========================================="
    echo "Role ID: $ROLE_ID"
    echo "Secret ID: $SECRET_ID"
    echo ""
done

echo "Vault setup completed successfully!"
echo ""
echo "Next steps:"
echo "1. Save the credentials above securely"
echo "2. Set up your services with the appropriate Role ID and Secret ID"
echo "3. Run the token generation service"
echo "4. Test service-to-service authentication"