#!/bin/sh

# Local Vault Setup Script for Docker
set -e

export VAULT_ADDR="http://vault:8200"
export VAULT_TOKEN="myroot"

echo "Waiting for Vault to be ready..."
until vault status > /dev/null 2>&1; do
    echo "Vault not ready, waiting..."
    sleep 2
done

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
echo "Creating client-service policy..."
vault policy write client-service - <<EOF
# Allow reading only own service tokens
path "service-tokens/data/{{identity.entity.aliases.auth_approle_*.metadata.role_name}}/*" {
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

# Create AppRole for client services
echo "Creating AppRole for client services..."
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

# Create specific service roles
for service in "user-service" "order-service" "payment-service"; do
    echo "Creating role for $service..."

    if [ "$service" = "order-service" ]; then
        # Order service is a server service
        policy="server-service"
    else
        # Other services are client services
        policy="client-service"
    fi

    vault write auth/approle/role/$service \
        token_policies="$policy" \
        token_ttl=1h \
        token_max_ttl=4h
done

# Get credentials and save to shared volume
mkdir -p /output

echo "Extracting credentials..."

# Token generator service credentials
vault read -field=role_id auth/approle/role/token-generator/role-id > /output/token-service-role-id
vault write -field=secret_id -f auth/approle/role/token-generator/secret-id > /output/token-service-secret-id

# User service credentials
vault read -field=role_id auth/approle/role/user-service/role-id > /output/user-service-role-id
vault write -field=secret_id -f auth/approle/role/user-service/secret-id > /output/user-service-secret-id

# Order service credentials
vault read -field=role_id auth/approle/role/order-service/role-id > /output/order-service-role-id
vault write -field=secret_id -f auth/approle/role/order-service/secret-id > /output/order-service-secret-id

# Payment service credentials
vault read -field=role_id auth/approle/role/payment-service/role-id > /output/payment-service-role-id
vault write -field=secret_id -f auth/approle/role/payment-service/secret-id > /output/payment-service-secret-id

echo "Credentials saved to /output/"

# Create a summary file
cat > /output/setup-summary.txt <<EOF
Vault Setup Complete!

Vault Address: http://localhost:8200
Root Token: myroot

Service Credentials have been saved to the credentials/ directory.

To connect to Vault from your host machine:
export VAULT_ADDR="http://localhost:8200"
export VAULT_TOKEN="myroot"

All AppRoles and policies have been configured successfully.
EOF

echo "Setup completed successfully!"
cat /output/setup-summary.txt