SHELL := /usr/bin/env bash
BUILD_DIR ?= .build
API_BINARY ?= $(BUILD_DIR)/kube-aiops-api
KUBE_AIOPS_TOOLS_DIR ?= $(HOME)/.local/share/kube-aiops/tools
export KUBE_AIOPS_TOOLS_DIR

.PHONY: help preflight platform-check api-fmt-check api-test api-build api-run api-contract-validate api-client-generate api-client-drift-check api-contract-check web-lint web-typecheck web-test web-build web-check web-docker-smoke web-e2e portal-deps cluster-deps portal-demo portal-demo-check


help:
	@echo "kube-aiops"
	@echo
	@echo "Platform baseline: Kubernetes v1.36.4 / Go 1.26.5"
	@echo "  make platform-check  校验 Kubernetes/Go/CI 基线一致性"
	@echo
	@echo "  make preflight     执行 Shell/YAML/Secret/RBAC/Kubernetes Schema 静态检查"
	@echo "  make cluster-deps 检测并安装缺失的 kubectl 和 Helm 3"
	@echo
	@echo "Phase 1.2 Portal Backend:"
	@echo "  make api-fmt-check          检查 Go 代码格式"
	@echo "  make api-test               执行 Go 单元测试"
	@echo "  make api-build              编译 kube-aiops-api"
	@echo "  make api-run                本地运行 kube-aiops-api"
	@echo "  make api-contract-validate  校验 OpenAPI、路由、Go DTO 和敏感字段边界"
	@echo "  make api-client-generate    从 OpenAPI 生成 TypeScript Client"
	@echo "  make api-client-drift-check 检查 TypeScript 生成物是否漂移"
	@echo "  make api-contract-check     执行完整 Phase 1.2.4 Contract Gate"
	@echo
	@echo "Phase 1.3 Web Portal:"
	@echo "  make web-lint          执行前端 Biome lint"
	@echo "  make web-typecheck     执行 TypeScript contract-aware typecheck"
	@echo "  make web-test          执行前端单元测试"
	@echo "  make web-build         构建生产静态资源"
	@echo "  make web-check         执行 lint/typecheck/test/build"
	@echo "  make web-docker-smoke  构建非 root Web 镜像并执行 smoke test"
	@echo "  make web-e2e           使用 headless Chrome 执行 Finding Portal E2E"
	@echo "  make portal-deps       检测并安装缺失或不兼容的 Go 和 Node.js"
	@echo "  make portal-demo       启动本地只读 Web Portal Demo"
	@echo "  make portal-demo-check 验证 Portal Demo 、事件与归档边界"
	@echo "  PORTAL_DEMO_HOST=127.0.0.1 PORTAL_DEMO_PORT=4173  # Portal Demo 默认监听地址和端口"

preflight:
	@bash ./preflight.sh

platform-check:
	@python3 tests/platform-baseline-test.py

api-fmt-check:
	@test -z "$$(gofmt -l api)" || { gofmt -d api; exit 1; }

api-test:
	@go test ./...

api-build:
	@mkdir -p "$(BUILD_DIR)"
	@go build -o "$(API_BINARY)" ./api/cmd/api

api-run:
	@go run ./api/cmd/api

api-contract-validate:
	@python tools/openapi/contract.py validate

api-client-generate:
	@python tools/openapi/contract.py generate --output web/src/api/generated.ts

api-client-drift-check:
	@python tools/openapi/contract.py drift

api-contract-check:
	@python tools/openapi/contract.py check

web-lint:
	@cd web && npm run lint

web-typecheck:
	@cd web && npm run typecheck

web-test:
	@cd web && npm run test

web-build:
	@cd web && npm run build

web-check: web-lint web-typecheck web-test web-build

web-docker-smoke:
	@set -Eeuo pipefail; \
		image="kube-aiops-web:ci"; \
		container="kube-aiops-web-ci"; \
		docker build --pull --build-arg NODE_BUILDER_IMAGE --build-arg NGINX_RUNTIME_IMAGE -f web/Dockerfile --tag "$${image}" .; \
		docker run --detach --name "$${container}" --publish 127.0.0.1:18081:8080 "$${image}"; \
		trap 'docker rm --force "'$${container}'" >/dev/null 2>&1 || true' EXIT; \
		for _ in $$(seq 1 20); do \
			if curl --fail --silent --show-error http://127.0.0.1:18081/portal-healthz >/tmp/portal-healthz.txt; then break; fi; \
			sleep 1; \
		done; \
		grep -qx 'ok' /tmp/portal-healthz.txt; \
		curl --fail --silent --show-error http://127.0.0.1:18081/ | grep -q 'kube-aiops 诊断控制台'; \
		docker logs "$${container}" | grep -E '\+0800\] "GET /portal-healthz HTTP/1\.[01]" 200 '

web-e2e:
	@cd web && npm run e2e

portal-deps:
	@bash scripts/host-deps.sh portal

cluster-deps:
	@bash scripts/host-deps.sh cluster

portal-demo:
	@bash scripts/portal-demo.sh

portal-demo-check:
	@bash scripts/portal-demo.sh --check
