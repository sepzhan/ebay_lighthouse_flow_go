include .env
export

# Extract version from the image tag in deploy-preprod.yaml
VERSION := $(shell grep 'lighthouse-flow:' .deploy/deploy-preprod.yaml | head -1 | sed 's/.*://g' | tr -d ' ')

.PHONY: run build clean push deploy-preprod deploy-prod portforward \
        bump bump-major bump-minor bump-patch \
        db-up db-down db-reset db-seed mock-n8n help

run:
	go run .

build:
	go build -o lighthouse-flow-go .

# ── Docker + Tess deploy ──────────────────────────────────────────────────────

push:
	docker build --push --platform=linux/amd64 --provenance=false -t hub.tess.io/nse/lighthouse-flow:$(VERSION) .

deploy-preprod:
#	tess kubectl -n nla-pre-prod delete deployment lighthouse-flow --ignore-not-found
	tess kubectl -n nla-pre-prod apply -f .deploy/deploy-preprod.yaml
#	tess kubectl -n nla-pre-prod get pods -l app=lighthouse-flow -w

deploy-prod:
	tess kubectl -n nla-prod apply -f .deploy/deploy-prod.yaml

portforward:
	tess kubectl -n nla-pre-prod port-forward deployment/lighthouse-flow 8080

# ── Version bumping ───────────────────────────────────────────────────────────
# Bumps the version in BOTH deploy files so they stay in sync.
# Usage: make bump          (patch, default)
#        make bump-minor
#        make bump-major

bump: bump-patch

bump-major:
	@MAJOR=$$(echo $(VERSION) | cut -d. -f1); \
	MINOR=$$(echo $(VERSION) | cut -d. -f2); \
	PATCH=$$(echo $(VERSION) | cut -d. -f3); \
	NEW_VERSION="$$((MAJOR + 1)).0.0"; \
	sed -i '' "s|lighthouse-flow:$(VERSION)|lighthouse-flow:$$NEW_VERSION|g" .deploy/deploy-preprod.yaml .deploy/deploy-prod.yaml; \
	echo "Bumped $(VERSION) → $$NEW_VERSION"

bump-minor:
	@MAJOR=$$(echo $(VERSION) | cut -d. -f1); \
	MINOR=$$(echo $(VERSION) | cut -d. -f2); \
	PATCH=$$(echo $(VERSION) | cut -d. -f3); \
	NEW_VERSION="$$MAJOR.$$((MINOR + 1)).0"; \
	sed -i '' "s|lighthouse-flow:$(VERSION)|lighthouse-flow:$$NEW_VERSION|g" .deploy/deploy-preprod.yaml .deploy/deploy-prod.yaml; \
	echo "Bumped $(VERSION) → $$NEW_VERSION"

bump-patch:
	@MAJOR=$$(echo $(VERSION) | cut -d. -f1); \
	MINOR=$$(echo $(VERSION) | cut -d. -f2); \
	PATCH=$$(echo $(VERSION) | cut -d. -f3); \
	NEW_VERSION="$$MAJOR.$$MINOR.$$((PATCH + 1))"; \
	sed -i '' "s|lighthouse-flow:$(VERSION)|lighthouse-flow:$$NEW_VERSION|g" .deploy/deploy-preprod.yaml .deploy/deploy-prod.yaml; \
	echo "Bumped $(VERSION) → $$NEW_VERSION"

clean:
	rm -f lighthouse-flow-go

# ── local database ────────────────────────────────────────────────────────────

db-up:
	docker compose up -d mysql
	@echo "Waiting for MySQL to be ready..."
	@until docker compose exec mysql mysqladmin ping -h localhost --silent 2>/dev/null; do sleep 1; done
	@echo "MySQL is ready at localhost:3306 (db=lighthouse_flow, user=root, no password)"

db-down:
	docker compose down

db-reset:
	docker compose down -v
	$(MAKE) db-up

db-seed:
	mysql -h 127.0.0.1 -u root lighthouse_flow < scripts/seed_local.sql

# ── local mock n8n ────────────────────────────────────────────────────────────

mock-n8n:
	go run scripts/mock_n8n.go

help:
	@echo "Usage:"
	@echo "  make run             - run the server (loads .env automatically)"
	@echo "  make build           - build the binary"
	@echo "  make push            - docker build + push to hub.tess.io (version=$(VERSION))"
	@echo "  make deploy-preprod  - tess kubectl apply to nla-pre-prod"
	@echo "  make deploy-prod     - tess kubectl apply to nla-prod"
	@echo "  make portforward     - forward localhost:8080 → nla-pre-prod/lighthouse-flow"
	@echo "  make bump            - bump patch version in both deploy yamls (alias: bump-patch)"
	@echo "  make bump-minor      - bump minor version"
	@echo "  make bump-major      - bump major version"
	@echo "  make db-up           - start local MySQL via Docker"
	@echo "  make db-down         - stop MySQL"
	@echo "  make db-reset        - wipe and recreate MySQL (drops all data)"
	@echo "  make db-seed         - re-run seed_local.sql against running MySQL"
	@echo "  make mock-n8n        - start mock n8n server on :9090"
