#!/bin/bash

# Start all services for local development
set -e

echo "Starting Vault Service-to-Service Authentication Services"
echo "========================================================"

# Check if .env file exists
if [[ ! -f .env ]]; then
    echo "Error: .env file not found. Please copy .env.template to .env and configure it."
    echo "cp .env.template .env"
    echo "# Edit .env with your HCP Vault credentials"
    exit 1
fi

# Load environment variables
set -a
source .env
set +a

echo "Environment loaded from .env"
echo ""

# Check required environment variables
if [[ -z "$VAULT_ADDR" ]]; then
    echo "Error: VAULT_ADDR not set in .env file"
    exit 1
fi

echo "Starting services with Docker Compose..."
docker-compose up --build -d

echo ""
echo "Waiting for services to start..."
sleep 10

echo ""
echo "Service Status:"
echo "==============="

# Check service health
echo -n "Token Service: "
if curl -s http://localhost:8080/health > /dev/null 2>&1; then
    echo "✅ Running"
else
    echo "❌ Not responding"
fi

echo -n "Token Manager: "
if curl -s http://localhost:8081/health > /dev/null 2>&1; then
    echo "✅ Running"
else
    echo "❌ Not responding"
fi

echo -n "Order Service: "
if curl -s http://localhost:8082/health > /dev/null 2>&1; then
    echo "✅ Running"
else
    echo "❌ Not responding"
fi

echo -n "User Service: "
if curl -s http://localhost:8083/health > /dev/null 2>&1; then
    echo "✅ Running"
else
    echo "❌ Not responding"
fi

echo ""
echo "Service Endpoints:"
echo "=================="
echo "Token Service:  http://localhost:8080"
echo "Token Manager:  http://localhost:8081"
echo "Order Service:  http://localhost:8082"
echo "User Service:   http://localhost:8083"

echo ""
echo "To test the system:"
echo "==================="
echo "./test/test-flow.sh     # Run integration tests"
echo "./test/load-test.sh     # Run load tests"

echo ""
echo "To stop services:"
echo "=================="
echo "docker-compose down"

echo ""
echo "To view logs:"
echo "============="
echo "docker-compose logs -f [service-name]"