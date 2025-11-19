export VAULT_ADDR=http://localhost:8200
export VAULT_ROLE_ID_FILE=../..//credentials/user-service-role-id
export VAULT_SECRET_ID_FILE=../..//credentials/user-service-secret-id
export TOKEN_SERVICE_URL=http://localhost:8080
export ORDER_SERVICE_URL=http://localhost:8082
export PORT=8083
go run ./...
