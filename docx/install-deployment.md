# kube-aiops 安装与部署

在已有 Kubernetes 集群中按顺序完成 [预检](#1-依赖和预检) → [迁移检查](#2-新装与旧版本迁移) → [准备镜像](#3-准备-api-和-web-镜像) → [部署 API 与 Web Portal](#4-部署-api-与-web-portal)。已有 K8sGPT 部署时，先核对其 Namespace、实例名和 Result。API 清单默认读取 `k8sgpt-operator-system/k8sgpt-engine`，使用其他实例时，按实际配置调整 API 清单中的 `K8SGPT_NAMESPACE` 和 `K8SGPT_NAME`，并核对 ServiceAccount 的读取权限。

部署基础服务后，可按需 [接入多个集群](#在控制台接入-kubernetes-集群)、[配置数据源](#配置可观测性来源) 和 [部署 HolmesGPT](#部署-holmesgpt)。API 和 Web 的 Docker 构建均以仓库根目录为上下文。

[V3 调查、工具、CLI、企微和备份](#v3-rollout) · [V3.1 跨端调查、共享通知与加密归档](#v31)

## 0. 验证 Portal Demo

在仓库根目录启动 Demo。尚未获取源码时，先执行第 1 节的克隆命令。Demo 使用简体中文样例数据，可在没有 kubeconfig、Kubernetes 集群和监控凭据的环境中运行。

```bash
PORTAL_DEMO_HOST=0.0.0.0 PORTAL_DEMO_PORT=4173 make portal-demo
```

打开 `http://<服务器IP>:4173/#/diagnostics` 查看本地只读样例。以下命令自动检查门户、原生资源和事件样例。

```bash
make portal-demo-check
```

检查结束后脚本自动退出并清理本次运行的临时文件。手动启动的 Demo 在启动终端按 Ctrl+C 停止，脚本会结束 Demo 进程并清理本次临时文件。[Portal Demo](portal-demo.md)

## 1. 依赖和预检

安装端准备 Git、Make、Bash、Python 3、PyYAML、curl、tar、sha256sum 和可访问目标集群的 kubeconfig。`make cluster-deps` 检查并安装缺少的 kubectl 和 Helm 3。构建镜像需要 Docker Buildx 和仓库推送权限。读取构建元数据和命令行验收需要 jq。节点需能拉取所用镜像，Engine Pod 需能访问 AI Provider。版本基线见 [platform-versions.env](../config/platform-versions.env)。

首次获取源码时执行：

```bash
git clone https://github.com/abchw517/kube-aiops.git
cd kube-aiops
```

在仓库根目录使用同一个 Bash 会话执行部署命令。默认以 kubeconfig 的当前 context 为目标，执行安装前确认输出的集群名称。

```bash
set -euo pipefail
make cluster-deps
export PATH="$PATH:${KUBE_AIOPS_TOOLS_DIR:-$HOME/.local/share/kube-aiops/tools}/bin"

target_context="$(kubectl config current-context)"
```

如需切换集群，单独赋值并切换 context。

```bash
target_context=your-cluster-context
kubectl config use-context "$target_context"
```

核对目标 context 和依赖。

```bash
printf '目标 context：%s\n' "$target_context"
kubectl version
python3 -c 'import yaml'
make platform-check
```

## 2. 新装与旧版本迁移

**新装**　从第 3 节直接准备 API 和 Web 镜像。无需安装 K8sGPT、注册 CRD 或提供 Engine Secret。默认 API 角色不读取诊断自定义资源。模型不可用不阻塞登录、资源发现、故障事件或知识检索。

### 存量实例切换清单

| 步骤 | 操作与放行条件 |
| --- | --- |
| 盘点 | 按实例记录环境、接入模式、旧采集器最近上报、告警覆盖、外部 API 与 MCP 消费者、范围绑定和角色。登记资源归属，标明共享 Operator、CRD 和 Secret。 |
| 备份 | 停写后制作一致的 SQLite 备份并验证能恢复。保留旧镜像、配置、采集任务和权限清单。对旧对象做按实例隔离的完整导出，确认 UID、命名空间和实例标签。导出文件按敏感资料保管。 |
| 离线归档 | 先在副本上演练。切换窗口暂停旧写入，用新二进制在停写库执行下述命令。对比总数、冲突数与未匹配复核键。抽查带复核、无原文、重名、跨租户四类链接。 |
| 切中心 | 部署新 API、Web、入口及 RBAC。核对绑定、权限、就绪和告警覆盖。旧列表、汇总、详情和关联接口经原授权后返回 410，错误码为 FINDINGS_RETIRED。MCP 客户端改用 list_incidents，其返回事件摘要。 |
| 切采集 | 先中心后采集器。各环境依次验收。旧数组仅兼容存量上报，不能建立新实例首次采集记录。成功接收 v2 后拒绝 v1 覆盖。检查采集时间、节点、命名空间、环境锁定及凭据轮换。 |
| 独立退役 | 至少观察完整采集、巡检和策略周期。确认所有调用方已切换、关键告警可见、可恢复后再停旧任务。按归属撤销旧授权，单独变更专用 Engine、Operator 和 Secret。共享命名空间与 CRD 不由本升级删除。 |

### 离线盘点授权与绑定

在升级前的 SQLite 一致性副本上执行。没有文件绑定时省略 `--bindings` 参数。报告包含账号、组和授权范围，应限制文件读取权限。

```bash
umask 077
python3 scripts/retirement_inventory.py /backup/portal.db --bindings /backup/holmes-bindings.json > /backup/retirement-inventory.json
```

按 `roles` 核对将停用和转为只读的授权，结合 `accounts` 的直接角色和继承组检查影响。报告只分析平台持久化的自定义授权，固定管理员、访客和外部授权策略需另行核对。逐项复查 `inactiveBindings` 的环境、业务及命名空间，按需建立独立的事件绑定。脚本不会修改数据库或将旧权限换成新操作权限。

### 归档导入与核对

命令以本地实例和一台 Push 实例为例。替换为原项目的实例 ID 和备份路径。导入器不访问集群。export 模式只接受无分页续标、最大 64 MiB 的完整 ResultList。禁止跨实例混用导出文件。snapshot 只读取该实例保留的最后一份旧数组。

```bash
AUTH_SQLITE_PATH=/backup/portal.db ARCHIVE_CLUSTER=local ARCHIVE_ENGINE_NAMESPACE=k8sgpt-operator-system ARCHIVE_ENGINE_NAME=k8sgpt-engine .build/kube-aiops-api archive-import < /backup/local-results.json
AUTH_SQLITE_PATH=/backup/portal.db ARCHIVE_CLUSTER=dev-yunfan-01 ARCHIVE_SOURCE=snapshot .build/kube-aiops-api archive-import
```

相同记录重跑应显示 `added=0`。同键内容不同会回滚整批。不同 UID 同名计入 `ambiguous_ids`，旧链接不猜测归属。所有集群导完后核对 `unmatched_review_keys_global`，不得将孤立复核强行拼到其他对象。存量事件和已发布知识保留，归档不会生成新事件。按旧书签打开历史详情，最多返回 50 个复核版本。

### 主动发现与灰度验收

新版本不再定期生成 Result。接入前核对监控是否覆盖以下信号。建议按实例设置集群标签，并校验命名空间归属。每类至少回放一条异常和一条恢复，核对监控触发、告警接收、总览可见、事件证据与恢复状态。采集失败要单独告警。

| 对象 | 核对信号 |
| --- | --- |
| Pod | 拉取失败、持续重启、Pending、OOM 与调度事件 |
| Deployment、StatefulSet、DaemonSet | 期望与可用副本持续不符、发布停滞 |
| PVC、节点 | Pending、挂载失败、NotReady、状态未知、磁盘或内存压力 |
| Job、CronJob | 失败、超期、漏调度，排除主动暂停 |
| Service、Ingress、HPA | 无可用后端、入口探测失败、取指标失败、扩容受限 |

[规则样例](../deploy/examples/observability/native-diagnosis.rules) 适用于已采集相应 kube-state-metrics 指标的 Prometheus 兼容系统。按实际标签与阈值调整，导入监控系统并核验告警路由。该文件不是 Kubernetes 清单。告警与故障事件分别计数，告警调查不会自动建单。

### 回滚边界

切换失败先暂停新采集与自动策略，保留增量事件、审计及知识数据。对账后恢复成套的旧 API、Web、配置、授权和切换前数据库，恢复旧采集任务并核对最后时间。已切换 v2 的实例不能仅靠降级采集器恢复。若已卸载旧组件，还需按旧发行包恢复依赖和对象。不要把旧库直接覆盖到仍有新写入的生产库。


## 3. 准备 API 和 Web 镜像

先创建本次发布目录，保存构建元数据和部署清单。

```bash
revision="$(git rev-parse --short=12 HEAD)"
release_dir="$PWD/.build/deploy/$target_context/$revision"
mkdir -p "$release_dir"
```

已有经过验收的 API 和 Web 镜像时，将完整的 `仓库/镜像@sha256:...` 分别赋给 `api_image` 和 `web_image`，然后进入部署步骤。构建镜像或读取已归档的 Buildx 元数据时，先填写实际发布仓库。

```bash
registry=mharbor-cs.cloud.kemai.cn/kube-aiops
```

按目标节点架构设置 `platforms`，可用 `kubectl get nodes -L kubernetes.io/arch` 查看。混合架构示例为 `linux/amd64,linux/arm64`。对外发布使用已提交身份集成的源码版本。

```bash
platforms=linux/amd64
docker login "${registry%%/*}"

docker buildx build --platform "$platforms" --push \
  --metadata-file "$release_dir/api-build.json" -t "$registry/api:$revision" .
docker buildx build --platform "$platforms" --push -f web/Dockerfile \
  --metadata-file "$release_dir/web-build.json" -t "$registry/web:$revision" .
```

Buildx 将发布的 digest 写入元数据，后续 Deployment 使用该 digest。预发验收后归档元数据和发布清单。生产推广时检出同一源码版本，将两个 Buildx 元数据文件恢复到当前环境的 `release_dir`，读取 digest。

```bash
api_digest="$(jq -er '."containerimage.digest" | select(test("^sha256:[0-9a-f]{64}$"))' "$release_dir/api-build.json")"
web_digest="$(jq -er '."containerimage.digest" | select(test("^sha256:[0-9a-f]{64}$"))' "$release_dir/web-build.json")"
api_image="$registry/api@$api_digest"
web_image="$registry/web@$web_digest"
printf '%s\n' "$api_image" "$web_image"
```

## 4. 部署 API 与 Web Portal

创建 Namespace 后，按 [生产身份接入](#生产身份接入) 准备账号和授权配置。

| 清单 | 用途 |
| --- | --- |
| [API Deployment](../deploy/api/deployment.yaml)、[Service](../deploy/api/service.yaml) | API 工作负载和 TCP 8080 ClusterIP Service |
| [API HTTPRoute](../deploy/api/httproute.yaml)、[NetworkPolicy](../deploy/api/networkpolicy.yaml) | `/api/v1`、`/apidox` 路由。API 入站允许指定 Gateway 代理和同命名空间 Web Pod |
| [Web Deployment](../deploy/web/deployment.yaml)、[Service](../deploy/web/service.yaml) | Web 工作负载和 TCP 8080 ClusterIP Service |
| [Web HTTPRoute](../deploy/web/httproute.yaml)、[NetworkPolicy](../deploy/web/networkpolicy.yaml) | `/` 路由。Web 入站允许指定 Gateway 代理，出站允许 API TCP 8080 和集群 DNS |

创建 Namespace、API ServiceAccount、只读 RBAC 和 API Service，再按实际镜像渲染两个 Deployment。HTTPRoute 和 NetworkPolicy 在配置 HTTPS 入口时应用。

```bash
kubectl apply -f deploy/api/namespace.yaml
kubectl apply -f deploy/api/serviceaccount.yaml -f deploy/api/clusterrole.yaml \
  -f deploy/api/clusterrolebinding.yaml -f deploy/api/service.yaml
kubectl set image --local -f deploy/api/deployment.yaml "api=$api_image" -o yaml \
  > "$release_dir/api.yaml"

kubectl set image --local -f deploy/web/deployment.yaml "web=$web_image" -o yaml \
  > "$release_dir/web.yaml"
cp deploy/web/service.yaml "$release_dir/web-service.yaml"
```

私有镜像仓库使用 `kube-aiops-system` 中预建的 `kubernetes.io/dockerconfigjson` Secret。在相应 Deployment 的 `spec.template.spec` 下合并以下字段，使用实际 Secret 名称。

```yaml
imagePullSecrets:
  - name: harbor-pull
```

继续 [生产身份接入](#生产身份接入)，完成 SQLite、API 清单和 HTTPS 入口配置。随后从控制台[配置数据源](#配置可观测性来源)。

#### 检查本地节点采集权限

部署或升级 API 后，用有权读取 Deployment 并模拟其 ServiceAccount 的账号核对集群级节点读取权限。默认检查 `kube-aiops-system/kube-aiops-api`，自定义部署可传入 `--namespace` 和 `--deployment`。

```bash
kube_context="$(kubectl config current-context)"
python3 scripts/check-api-node-rbac.py --context "$kube_context"
```

若返回缺少权限，确认目标上下文及服务账号后，由有权管理集群 RBAC 的管理员对同一命令追加 `--repair`。脚本仅向该 API 的专用 ServiceAccount 授予集群级 `list nodes`，并重新检查生效结果。在「资源管理 → Kubernetes 集群管理」对本地自动采集实例点「重新校验」，确认节点列表恢复。

### 应用清单并等待就绪

在应用前检查清单。Web 示例的副本和资源按实际容量调整。

```bash
kubectl apply --dry-run=server -f "$release_dir/api.yaml" -f "$release_dir/web.yaml" -f "$release_dir/web-service.yaml"
kubectl apply -f "$release_dir/api.yaml" -f "$release_dir/web.yaml" -f "$release_dir/web-service.yaml"
kubectl -n kube-aiops-system rollout status deployment/kube-aiops-api --timeout=180s
kubectl -n kube-aiops-system rollout status deployment/kube-aiops-web --timeout=180s
kubectl -n kube-aiops-system get pods,svc
```

## 生产部署

准备同一源码版本的 API 与 Web 镜像及已验收的 digest。依次配置 SQLite、应用工作负载、发布同源 HTTPS 入口并初始化管理员。LDAP 按需在首次登录后配置。

### 生产身份接入

以下步骤适用于全新部署。SQLite 在首次启动时初始化，首次登录后通过 Portal 管理账号、权限和 LDAP 配置。按顺序完成存储和清单配置、首次改密、本地账号授权，再按需启用 LDAP。

#### 1. 创建 SQLite PVC

API 和 Web 镜像需包含 SQLite 与系统管理功能。先完成 [部署 API 与 Web Portal](#4-部署-api-与-web-portal) 中的镜像渲染，准备本次发布的 `api.yaml`、`web.yaml` 和 `web-service.yaml`，暂缓应用 Deployment。

```bash
kubectl apply -f deploy/api/namespace.yaml
kubectl get storageclass
kubectl apply -f deploy/examples/identity/pvc.yaml
kubectl -n kube-aiops-system get pvc kube-aiops-identity
```

示例使用默认 StorageClass，申请 1 GiB 的 `ReadWriteOnce` 卷。没有默认 StorageClass 时，在 PVC 的 `spec.storageClassName` 指定实际名称。若存储类采用 `WaitForFirstConsumer`，PVC 会在 API Pod 调度时绑定。

#### 2. 配置 API 并发布 HTTPS 入口

把以下片段合并到本次发布的 `api.yaml`。保留原有 Deployment 字段、容器镜像、探针和环境变量。将 `AUTH_ORIGIN` 改为浏览器实际访问的 HTTPS 来源，只填写协议、主机和非默认端口。Portal 和 API 使用同一个来源。

```yaml
spec:
  replicas: 1
  strategy:
    type: Recreate
  template:
    spec:
      securityContext:
        fsGroup: 65532
      containers:
        - name: api
          env:
            - name: AUTH_ORIGIN
              value: https://kube-aiops.example.com
            - name: AUTH_SQLITE_PATH
              value: /var/lib/kube-aiops/identity.db
            - name: AUTH_BOOTSTRAP_ADMIN
              value: "true"
          volumeMounts:
            - name: identity-db
              mountPath: /var/lib/kube-aiops
      volumes:
        - name: identity-db
          persistentVolumeClaim:
            claimName: kube-aiops-identity
```

API 以 UID/GID 65532 运行，PVC 挂载目录需要可写。单副本配合 `Recreate` 使用同一个 SQLite 卷。默认会话有效期为 30 分钟，可在系统管理调整。API 重启后需重新登录。

执行 [应用清单并等待就绪](#应用清单并等待就绪)，然后按 [挂载 HTTPS 入口](#挂载-https-入口) 应用两条 HTTPRoute。初始化期间将 HTTPS 入口限制在部署人员可访问的范围内。用实际域名检查入口。

```bash
kubectl -n kube-aiops-system get pvc kube-aiops-identity
kubectl -n kube-aiops-system rollout status deployment/kube-aiops-api --timeout=180s
kubectl -n kube-aiops-system rollout status deployment/kube-aiops-web --timeout=180s
curl -fsS https://kube-aiops.example.com/portal-healthz
curl -sS -o /dev/null -w '%{http_code}\n' https://kube-aiops.example.com/api/v1/diagnostics/incidents
```

PVC 应为 `Bound`，匿名诊断请求应返回 `401`。

#### 3. 初始化管理员并关闭引导

1. 打开 `https://kube-aiops.example.com`，选择本地账号登录，输入账号 `admin` 和初始密码 `admin123`。Portal 会直接进入改密页面，改密前只能查看登录状态、修改密码或退出。
2. 在首次改密页面输入当前密码和至少 12 字节的新密码。保存后会话立即失效，用新密码重新登录，确认页面出现 **系统管理**。
3. 从本次发布的 `api.yaml` 删除 `AUTH_BOOTSTRAP_ADMIN`，并更新运行中的 Deployment。

```bash
kubectl -n kube-aiops-system set env deployment/kube-aiops-api AUTH_BOOTSTRAP_ADMIN-
kubectl -n kube-aiops-system rollout status deployment/kube-aiops-api --timeout=180s
```

再次用新密码登录，确认管理员密码已持久化。保留 PVC 供后续发布使用。SQLite 已存在管理员时会保留该账号和密码。

#### 4. 验证本地角色并配置接口权限

1. 进入 **系统管理 → 用户管理**，创建一个本地访客，使用至少 12 字节的临时密码。以访客登录并改密，确认可只读访问研发和测试范围。
2. 要为 LDAP 员工配置细粒度权限，先接入 LDAP 并让员工登录一次，再进入 **系统管理 → 权限管理 → 角色配置 → 新建角色**。勾选查询诊断列表、详情及所需证据等动作，或者批量勾选当前筛选结果。
3. 选择数据范围，点击 **添加到授权清单 → 保存角色 → 确认保存**。研发及测试可使用环境级范围，预发布及生产的命名空间动作需指定实际实例、业务线和命名空间。
4. 在 **用户管理** 向测试员工授予该角色，或将角色关联到用户组后添加成员。从独立会话验证授权范围与只读动作生效，以及未经授予的接口和范围被拒绝。授权来源可在账号详情核对。

#### 5. 按需接入 LDAP / Active Directory

准备域控的 LDAPS 域名、只读搜索账号和密码。确认 API Pod 能解析域控域名，并可访问 TCP 636（LDAPS）或 389（明文 LDAP）。网页验证并保存后，LDAP 配置和搜索密码写入身份 SQLite 数据库。

使用私有 CA 时，准备签发域控证书的 CA 链并创建下方 Secret。

```bash
kubectl -n kube-aiops-system create secret generic kube-aiops-ldap \
  --from-file=ca.crt=/secure/ad-ca.crt
```

向 `api.yaml` 追加以下配置，保留 SQLite 挂载。域控证书使用系统受信任的 CA 时，可省略 `AUTH_LDAP_CA_FILE`、`ldap` 卷及挂载。

```yaml
spec:
  template:
    spec:
      containers:
        - name: api
          env:
            - name: AUTH_LDAP_CA_FILE
              value: /etc/kube-aiops/ldap/ca.crt
          volumeMounts:
            - name: ldap
              mountPath: /etc/kube-aiops/ldap
              readOnly: true
      volumes:
        - name: ldap
          secret:
            secretName: kube-aiops-ldap
```

```bash
kubectl apply -f "$release_dir/api.yaml"
kubectl -n kube-aiops-system rollout status deployment/kube-aiops-api --timeout=180s
```

管理员重新登录，进入 **系统管理 → 认证配置**，按目录结构填写。填写搜索密码、**LDAP 测试员工账号**和该员工的密码，再点 **运行测试**。测试依次检查目录连接、搜索账号绑定、唯一员工查询和员工本人认证。通过后在 5 分钟内点击 **保存并启用**。修改草稿后须重新验证。测试不创建用户或会话，测试失败时当前配置继续生效。

连接模式由 URL 决定。使用 `ldap://` 时需在页面勾选「允许明文 LDAP」，搜索账号和员工凭据会以明文传输。原来使用 `ldap://` 的已保存配置在升级后需要用本地管理员重新测试并保存。采用环境变量配置时，使用 `AUTH_LDAP_ALLOW_PLAIN=true` 显式启用明文 LDAP。

若 LDAPS 的「目录连接」失败，从 API Pod 的网络环境验证证书。设置 `ldap_host` 为 URL 中的域名，`ldap_ca` 为 API 使用的签发 CA 链文件。使用系统受信任的 CA 时，可省略 `-CAfile`。

```bash
openssl s_client -connect "${ldap_host}:636" -servername "$ldap_host" \
  -verify_hostname "$ldap_host" -verify_return_error -CAfile "$ldap_ca" </dev/null
```

默认无需配置 `AUTH_LDAP_ENCRYPTION_KEY_FILE`，搜索密码直接保存在 SQLite 中。数据库及备份包含可读取的搜索密码，应限制文件访问权限。测试员工密码只用于当次验证。修改 URL 或搜索 DN 时需重新填写搜索密码。

已有加密配置仍可使用原密钥。移除原密钥后，本地管理员可重新填写搜索密码，运行测试并保存，以恢复 LDAP 登录。部署显式提供密钥时，API 仍可对 SQLite 中的搜索密码加密。若外部集群凭据也在复用该密钥，变更挂载前需确保 `CLUSTER_CREDENTIAL_KEY_FILE` 指向相同密钥。

| 字段 | AD 示例 |
| --- | --- |
| LDAP URL | `ldaps://ad.example.com:636` 或 `ldap://ad.example.com:389`（需明确允许明文 LDAP） |
| LDAP 搜索密码 | 搜索账号的密码 |
| LDAP 搜索 DN | `cn=kube-aiops-reader,ou=service,dc=example,dc=com` |
| LDAP 基础 DN | `dc=example,dc=com` |
| LDAP 用户 UID | `sAMAccountName` |
| LDAP 附加用户过滤器 | `(objectClass=user)`，可留空。沿用带 `%s` 的旧模板时请留空 UID |
| LDAP 用户搜索范围 | 子树（默认），可选单层或基础对象 |
| LDAP 组成员属性 | `memberOf` |
| LDAP 组基础 DN | 可选，例如 `OU=Groups,DC=example,DC=com` |
| LDAP 组过滤器 | 可选，例如 `(objectClass=group)` |
| LDAP 组搜索范围 | 默认子树，也可选单层或基础对象 |
| LDAP 测试用户名 | 例如 `alice`，仅用于本次测试 |

在独立浏览器会话勾选 LDAP 登录，用测试员工完成首次登录。随后由管理员在「用户管理」找到该账号，按第 4 步直接授予角色，或将员工加入关联了所需角色的平台用户组。再用未获相关授权的账号确认诊断访问受限。LDAP 密码由目录服务验证，平台保存员工身份和组信息。

##### 验收管理员组继承

1. 用超级管理员进入 **系统管理 → 权限管理 → 用户组 → 新建用户组**，勾选 **系统管理员**，核对成员影响后确认保存。
2. 在用户管理中将测试 LDAP 员工加入该组。员工重新登录后，在账号详情核对「用户组 → 系统管理员」来源，并验证系统管理可用。
3. 从组上取消关联后再次核对影响预览。仅通过该组获得管理员角色的员工需要重新登录，有其他来源的成员继续保留管理员权限。
4. 以普通系统管理员登录，核对管理员组可查看，角色和成员关联的写入口由超级管理员控制。保存结果可定位到操作审计。

升级时同步发布本次 API 与 Web 镜像并保留现有身份 SQLite 挂载。已有账号、组和直授权限随原数据保留。新增管理员组授权由超级管理员明确提交。


#### 6. 核对部署结果

```bash
kubectl -n kube-aiops-system get deployment kube-aiops-api kube-aiops-web
kubectl -n kube-aiops-system get pvc kube-aiops-identity
kubectl -n kube-aiops-system logs deployment/kube-aiops-api --tail=100
```

API 和 Web 应各自就绪，PVC 为 `Bound`。若 API 在启动时退出，核对 `AUTH_ORIGIN`、PVC 写权限和引导配置。若 LDAP 登录返回服务不可用，核对域控连通性、证书链、搜索账号凭据和过滤器。完成验收后按发布流程开放入口，并将 SQLite 与凭据加密密钥纳入同一备份和恢复计划。

### 挂载 HTTPS 入口

由平台在目标 Gateway 的命名空间准备签发给 `portal_host` 的 TLS Secret。以下是可合并到目标 Gateway 的 `spec.listeners` 中的监听器示例。使用实际证书 Secret 名称，已有共享 listener 可沿用平台的证书和命名空间授权配置。配置方式见 [Gateway API TLS](https://gateway-api.sigs.k8s.io/guides/user-guides/tls/) 和 [跨命名空间挂载](https://gateway-api.sigs.k8s.io/guides/user-guides/multiple-ns/)。

```yaml
- name: https
  hostname: kube-aiops.example.com
  protocol: HTTPS
  port: 443
  tls:
    mode: Terminate
    certificateRefs:
      - kind: Secret
        name: kube-aiops-tls
  allowedRoutes:
    namespaces:
      from: Selector
      selector:
        matchLabels:
          kubernetes.io/metadata.name: kube-aiops-system
```

按环境将 `portal_host` 解析到 Gateway 地址。两个 HTTPRoute 使用同一个域名和 HTTPS listener。API 路由将 `/api/v1` 和 `/apidox` 转发到 API Service，Web 路由将 `/` 转发到 Web Service。

将 [API](../deploy/api) 和 [Web](../deploy/web) 的 HTTPRoute 与 NetworkPolicy 复制到本次发布目录。

```bash
cp deploy/api/httproute.yaml "$release_dir/api-route.yaml"
cp deploy/web/httproute.yaml "$release_dir/web-route.yaml"
cp deploy/api/networkpolicy.yaml "$release_dir/api-networkpolicy.yaml"
cp deploy/web/networkpolicy.yaml "$release_dir/web-networkpolicy.yaml"
```

在两份 Route 中填写实际 Gateway 名称、命名空间、listener 名称和域名。集群需要支持 NetworkPolicy 的 CNI。根据实际 Gateway 数据面 Pod 的命名空间和标签调整两份策略的入站选择器。

| 流量 | 允许范围 |
| --- | --- |
| Gateway → Web / API | 指定 Gateway 数据面 Pod → TCP 8080 |
| Web → API | 同命名空间的 Web Pod → API Pod TCP 8080。Web Pod 内可通过 `http://kube-aiops-api:8080` 访问 API Service |
| Web → DNS | `kube-system` 中标签为 `k8s-app=kube-dns` 的 DNS Pod，UDP/TCP 53 |

使用 NodeLocal DNSCache 或自定义 DNS 时，应用前根据 Web Pod 的 `/etc/resolv.conf` 和 CNI 的 DNS 策略调整 Web 出站规则。API 的出站由集群现有策略管理，需允许 DNS、Kubernetes API 和已启用的上游。

应用策略前确认 API 已在 `production` 模式成功启动。用实际值设置以下变量并核对 Gateway 与数据面 Pod。

```bash
portal_host=kube-aiops.example.com
gateway_namespace=envoy-gateway-system
gateway_name=production-gateway
proxy_namespace=envoy-gateway-system

kubectl -n "$gateway_namespace" wait --for=condition=Programmed "gateway/$gateway_name" --timeout=120s
kubectl -n "$gateway_namespace" get gateway "$gateway_name" -o jsonpath='{.status.addresses[*].value}{"\n"}'
kubectl -n "$proxy_namespace" get pods \
  -l "gateway.envoyproxy.io/owning-gateway-namespace=$gateway_namespace,gateway.envoyproxy.io/owning-gateway-name=$gateway_name"

kubectl apply --dry-run=server -f "$release_dir/api-networkpolicy.yaml" -f "$release_dir/web-networkpolicy.yaml" \
  -f "$release_dir/api-route.yaml" -f "$release_dir/web-route.yaml"
kubectl apply -f "$release_dir/api-networkpolicy.yaml" -f "$release_dir/web-networkpolicy.yaml"
kubectl apply -f "$release_dir/api-route.yaml" -f "$release_dir/web-route.yaml"
kubectl -n kube-aiops-system get httproute kube-aiops-api kube-aiops-web -o yaml
```

核对两条 Route 在目标 listener 下的 `Accepted=True`、`ResolvedRefs=True`，以及状态所对应的当前 generation。若使用预发域名，在完成验收后再切生产 DNS 或流量。

### 验收、发布与回滚

先验证 TLS、页面和 API 访问控制。对于将未认证请求转交给 API 的入口，下面的请求应返回 `401`；若入口统一跳转登录，在预发通过受控测试路径复验应用层 `401`。

```bash
portal_url="https://$portal_host"
curl -fsS --max-time 10 "$portal_url/portal-healthz"
curl -fsS --max-time 10 -o /dev/null "$portal_url/"
test "$(curl -sS --max-time 10 -o /dev/null -w '%{http_code}' \
  "$portal_url/api/v1/diagnostics/incidents")" = 401
```

使用已获准的登录会话在浏览器完成列表、详情和证据验收。自动验收时，可将认证 Header 或 Cookie 交由受控的 curl 配置文件提供。`allowed_curl_config` 和 `denied_curl_config` 分别对应允许和缺少 `findings:list` 权限的已认证账号。

```bash
curl --config "$allowed_curl_config" -fsS --max-time 10 "$portal_url/api/v1/diagnostics/incidents" |
  jq -e '.items | type == "array"' >/dev/null
test "$(curl --config "$denied_curl_config" -sS --max-time 10 -o /dev/null -w '%{http_code}' \
  "$portal_url/api/v1/diagnostics/incidents")" = 403
```

| 检查 | 放行标准 |
| --- | --- |
| 认证和授权 | 具备目标能力的账号读取列表、详情和关联证据成功；无权账号对同一受保护资源收到 `403`；跨命名空间请求无法读取范围外的数据 |
| 事件与证据 | 采集授权范围的事件证据，验证失效、拒绝、来源不可用及正常恢复。归档不出现在当前总数中。 |
| 审计 | API 审计记录能关联到同一次请求，日志中无明文凭据 |
| 稳定性 | API 和 Web rollout 完成，探针稳定；Operator 无新增 OOM 重启，主要请求的错误率和延迟符合本次发布标准 |

生产沿用预发已验证的清单和 digest。保留本次以及上一版的 `api.yaml`、`web.yaml`、`web-service.yaml`、两份 Route、两份 NetworkPolicy、镜像 digest 和身份策略版本。出现故障时，恢复上一版相互兼容的身份策略与发布清单，再复验。

```bash
previous=/path/to/previous-approved-release
manifests=(
  -f "$previous/api.yaml" -f "$previous/web.yaml" -f "$previous/web-service.yaml"
  -f "$previous/api-networkpolicy.yaml" -f "$previous/web-networkpolicy.yaml"
  -f "$previous/api-route.yaml" -f "$previous/web-route.yaml"
)
kubectl apply --dry-run=server "${manifests[@]}"
kubectl apply "${manifests[@]}"
kubectl -n kube-aiops-system rollout status deployment/kube-aiops-api --timeout=180s
kubectl -n kube-aiops-system rollout status deployment/kube-aiops-web --timeout=180s
```

首次发布且尚无上一版时，撤销本次新增的流量入口并保留工作负载供排查。升级回滚参照第 2 节。

## 在控制台接入 Kubernetes 集群

以系统管理员身份打开 **资源管理 → Kubernetes 集群管理 → 接入集群**。本地集群由平台自动发现，直接在列表中查看或编辑归属。远端集群从同一个入口选择接入方式。

1. **外部直连**使用 HTTPS API 地址和目标集群专用只读凭据。检查节点和命名空间读取，以有效节点样本确定首次采集。观测源单独配置。
2. **采集上报**在控制台登记启用实例并保存一次性凭据。在目标集群准备 `kube-aiops-system` 和 `kube-aiops-collector` Secret 的 `token` 键。替换[采集清单](../deploy/collector/cronjob.yaml)中的镜像、中心 HTTPS 地址和实例 ID。新版请求使用 `X-Snapshot-Version: 2`、Bearer 凭据及 RFC3339 格式的 `X-Snapshot-Captured-At`，请求体包含 `version: 2`、非空 nodes 和 namespaces。拒绝超过 15 分钟、未来超过 1 分钟或乱序的数据，失败保留最后有效快照。
3. 在 **系统管理 → 权限管理** 按目标实例和命名空间授权，再用值班账号检查「诊断总览」中的集群筛选和诊断数据。

详细表单和凭据要求见[资源管理 · Kubernetes 集群管理](resource-management/04-development-tasks.md#kubernetes-集群管理当前实现)。

## 启用事件 RCA 与追问

在 AI 服务配置中选择「故障根因分析」，按实际事件的环境、业务、集群及命名空间绑定可用模型。旧复核绑定仅供删除，不转换成新模型授权。在角色中分别核对事件、证据、RCA 读取与运行、修订、追问和知识创建权限。授权账号在事件详情采集证据，运行 RCA 并检查引用。完整 RCA 页面支持追问、按版本创建知识草稿和关联已发布手册。旧复核写权限不会自动转换为上述权限。


## 配置可观测性来源

新增连接统一从 **资源管理 → 数据源管理 → 新增数据源** 操作。先在 API 发布清单中批准服务地址，再在 Portal 填写凭据、配置范围和验证连接。Kubernetes Events 通过本地或外部直连集群的 Kubernetes API 及 RBAC 读取。

### 批准数据源地址

在 API Deployment 的容器 `env` 中加入需要使用的条目，并换成实际 HTTPS 基地址。保留反向代理路径前缀。同类型多个地址可用逗号分隔。Zabbix 批准实际 JSON-RPC 地址，表单可填写站点基地址，平台会规范化路径。

```yaml
- name: DIAGNOSTIC_ZABBIX_ENDPOINTS
  value: https://zabbix.example.com/api_jsonrpc.php
- name: DIAGNOSTIC_PROMETHEUS_ENDPOINTS
  value: https://monitor.example.com/prometheus
- name: DIAGNOSTIC_VICTORIALOGS_ENDPOINTS
  value: https://logs.example.com
- name: DIAGNOSTIC_ALERTMANAGER_ENDPOINTS
  value: https://monitor.example.com/alertmanager
- name: DIAGNOSTIC_GRAFANA_ENDPOINTS
  value: https://grafana.example.com
```

API 启动时读取地址清单。更新后应用本次 API 发布清单并等待就绪。确认 API Pod 能访问上游，且信任 HTTPS 证书。

```bash
kubectl apply --dry-run=server -f "$release_dir/api.yaml"
kubectl apply -f "$release_dir/api.yaml"
kubectl -n kube-aiops-system rollout status deployment/kube-aiops-api --timeout=180s
```

### 在控制台接入并验证

| 来源 | 配置与验收 |
| --- | --- |
| Zabbix | 填写名称、允许的地址和只读 Token 或账号密码。点击「测试连接」，选择环境、业务和主机组，预览问题并「保存并启用」。后台同步后在诊断总览检查告警。 |
| Prometheus | 选择环境、业务和实例。共享端点还要填写上游标签及精确值。测试连接、按页面提示预览范围并保存，进入有指标证据的诊断详情验收。 |
| VictoriaLogs | 选择环境、业务和实例。共享端点填写字段和精确值，按上游配置填写租户 AccountID、ProjectID。通过连接和范围验证后，在诊断详情检查日志证据。 |
| Alertmanager | 配置环境、业务、实例和共享端点标签，按需包含静默或抑制告警。保存后在总览验收告警同步，在诊断详情核对关联证据。 |
| Grafana | 使用 Service Account Token 测试连接，在表单选择仪表盘并保存。用相同实例范围的诊断记录确认仪表盘入口。 |

查询正常但没有证据时，检查集群和命名空间范围、资源标签或字段及查询窗口。地址未获允许时核对审批清单、HTTPS 基地址和代理前缀。证书或认证失败时，从 API Pod 所在网络排查信任链、连通性和凭据。更多配置和故障处理见[资源管理设计](resource-management/design.md)。

已有使用环境变量接入的 Prometheus、VictoriaLogs 和 Alertmanager 仍由代码兼容。向控制台迁移时，在同一实例验证来源与证据后，再按本次发布计划清理旧配置。升级或者迁移数据时，同时保留 SQLite 和凭据加密所需文件。

## 部署 HolmesGPT

建议先接一条 Zabbix 告警，跑通后再扩展到 Alertmanager、事件 RCA 和 Wiki。本例使用智谱 BigModel 的 `glm-5.2`，命名空间和 Helm 发布名均为 `holmes-pilot`，模型别名为 `accurate-model`。在一台已配置集群访问权限的管理机上，从 kube-aiops 仓库根目录执行。准备 Helm 3、kubectl 和有效的智谱 BigModel API Key。

```bash
kubectl config current-context
kubectl -n kube-aiops-system get deployment kube-aiops-api kube-aiops-web
helm version --short
```

确认使用当前 API、Web 和正确的集群。对每个使用 RCA 的数据范围逐条核对 Holmes 绑定。

### 1. 创建命名空间、服务账号与模型 Secret

```bash
kubectl create namespace holmes-pilot --dry-run=client -o yaml | kubectl apply -f -
nano holmes-prerequisites.yaml
```

将以下内容保存到 `holmes-prerequisites.yaml`。

```yaml
apiVersion: v1
kind: ServiceAccount
metadata:
  name: holmes-model-only
automountServiceAccountToken: false
---
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: allow-portal-api
spec:
  podSelector:
    matchLabels:
      app: holmes
  policyTypes:
    - Ingress
  ingress:
    - from:
        - namespaceSelector:
            matchLabels:
              kubernetes.io/metadata.name: kube-aiops-system
          podSelector:
            matchLabels:
              app.kubernetes.io/name: kube-aiops-api
      ports:
        - protocol: TCP
          port: 5050
```

应用清单。如果 `holmes-model` 已存在，跳过 `create secret`，直接运行 `edit secret`。

```bash
kubectl -n holmes-pilot apply -f holmes-prerequisites.yaml
kubectl -n holmes-pilot create secret generic holmes-model
kubectl -n holmes-pilot edit secret holmes-model
```

在打开的编辑器中，将以下两行加到 YAML 顶层，与 `metadata` 同级。把占位文字替换成完整的智谱 API Key，然后保存退出。Kubernetes 会把该值写入 `data.api-key`。[Kubernetes Secret 文档](https://kubernetes.io/docs/concepts/configuration/secret/#constraints-on-secret-names-and-data)

```yaml
stringData:
  api-key: "这里粘贴智谱 API Key"
```

确认 Secret 已存在且 `DATA` 至少为 `1`。

```bash
kubectl -n holmes-pilot get secret holmes-model
```

此处的入站策略依赖集群 CNI 执行 NetworkPolicy。生产还需按现有网络规范限制 Holmes 的出站访问，只允许 DNS、模型和获准的数据源。

### 2. 安装 Holmes 并验证模型

打开 `holmes-values.yaml`，保存下面的配置。若文件已有自定义配置，更新其中的密钥引用和 `accurate-model`，其他配置继续沿用。`ZHIPU_API_KEY` 由 Pod 从 Secret 读取。

```bash
nano holmes-values.yaml
```

```yaml
createServiceAccount: false
customServiceAccountName: holmes-model-only
enableTelemetry: false
mcp_servers: {}
toolsets:
  core_investigation: {enabled: false}
  kubernetes/core: {enabled: false}
  kubernetes/logs: {enabled: false}
  robusta: {enabled: false}
  internet: {enabled: false}
  prometheus/metrics: {enabled: false}
  skills: {enabled: false}
  connectivity_check: {enabled: false}
  bash: {enabled: false}
additionalEnvVars:
  - name: ZHIPU_API_KEY
    valueFrom:
      secretKeyRef:
        name: holmes-model
        key: api-key
modelList:
  accurate-model:
    model: openai/glm-5.2
    api_base: https://open.bigmodel.cn/api/paas/v4
    api_key: envRef:ZHIPU_API_KEY
```

`openai/` 表示使用 OpenAI 兼容接口，实际请求发往 `api_base` 指定的智谱地址。兼容客户端会追加 `/chat/completions`。使用 OpenAI 时，在第 1 步填写 OpenAI 的密钥，配置中把两处 `ZHIPU_API_KEY` 改成 `OPENAI_API_KEY`，模型改成 `openai/gpt-4.1` 并删除 `api_base` 行。[HolmesGPT OpenAI 兼容配置](https://holmesgpt.dev/0.48.0/ai-providers/openai-compatible/) · [智谱 GLM-5.2 接口](https://docs.bigmodel.cn/cn/guide/models/text/glm-5.2)

```bash
helm repo add robusta https://robusta-charts.storage.googleapis.com
helm repo update robusta
helm upgrade --install holmes-pilot robusta/holmes --version 0.48.0 \
  -n holmes-pilot -f holmes-values.yaml --atomic --timeout 5m
kubectl -n holmes-pilot rollout status deployment/holmes-pilot-holmes --timeout=180s
kubectl -n holmes-pilot get pods,svc
```

Service 为 `holmes-pilot-holmes`，端口为 `80`。从容器内通过本地端口检查就绪状态和实际模型调用。

```bash
kubectl -n holmes-pilot exec deployment/holmes-pilot-holmes -- \
  curl -fsS --max-time 5 -w '\nHTTP %{http_code}\n' http://127.0.0.1:5050/readyz

kubectl -n holmes-pilot exec deployment/holmes-pilot-holmes -- \
  curl -fsS --max-time 45 -w '\nHTTP %{http_code}\n' http://127.0.0.1:5050/api/chat \
  -H 'Content-Type: application/json' \
  -d '{"ask":"请只回复 OK","model":"accurate-model"}'
```

两条请求均返回 `HTTP 200`，且第二条返回的 JSON 中 `analysis` 有内容后，再配置 Portal。Portal 通过 Holmes 的模型列表发现别名 `accurate-model`。试点只配置了这一个别名时，页面的两个档位都可以选它。用于 事件 RCA 时，还要用实际模型验证 `response_format`。如需让 Holmes 查询实时指标或日志，按试点范围单独配置只读数据源和凭据。[Chart 配置](https://holmesgpt.dev/0.48.0/reference/helm-configuration/) · [HTTP API](https://holmesgpt.dev/0.48.0/reference/http-api/)

仅轮换 Secret 中的密钥时，保存后重启 Deployment，再复跑模型验证。

```bash
kubectl -n holmes-pilot rollout restart deployment/holmes-pilot-holmes
kubectl -n holmes-pilot rollout status deployment/holmes-pilot-holmes --timeout=180s
```

使用内网 vLLM 时，按实际模型和 OpenAI 兼容 API 地址修改 Chart 配置，再复跑本节检查。

### 3. 在页面添加数据范围绑定

升级 kube-aiops API 和 Web 到包含页面绑定的版本。已经运行 Holmes 0.48.0 的 `holmes-pilot` 可直接使用。API 默认探测 `http://holmes-pilot-holmes.holmes-pilot.svc/readyz`，不需要 Kubernetes Service 列表权限。

1. 以平台管理员登录 **AI 服务 → AI 服务配置**。Holmes 服务卡片分别展示试点服务就绪状态和已绑定范围数。使用「重新读取配置」复查。
2. 点击「新增范围绑定」。Zabbix 和 Alertmanager 可以从已启用的数据源中选择，页面带出范围 ID。也可以在 **资源管理 → 数据源管理** 的目标数据源操作菜单中点击「绑定 Holmes」，直接带入该数据源。
3. Alertmanager 告警有 `namespace` 时填写该值，只有告警没有此字段时才留空。点击「发现模型」，选中 `accurate-model`，再点击「保存并启用绑定」。绑定写入 Portal 的 SQLite，后续请求生效，无需创建 `bindings.json`、更新 Secret 或重启 Pod。
4. 可选调整档位。打开连接的「编辑」或「新增模型连接」，发现模型、设置档位并保存草稿，再点击「发布配置」。试点只配置一个别名时，两个档位都可选择它。发布校验失败时继续使用上一个生效版本。

| 绑定类型 | 范围匹配 |
| --- | --- |
| Zabbix | 选择数据源，由页面带出数据源 ID、环境和业务。 |
| Alertmanager | 选择数据源，由页面带出数据源 ID、环境、业务和集群。填写告警自身的命名空间。 |
| 事件 RCA | 填写事件详情中的环境、业务、集群 ID 和命名空间。 |
| 知识问答 | 固定范围 `wiki / published-excerpts`。新装使用共享 pilot 的 Wiki 专用入口，已有部署可在迁移期间使用独立服务。 |

页面新增的诊断范围使用共享的无工具试点实例。自定义 Service 名称、命名空间或内网 HTTPS 时，在 API Deployment 设置 `HOLMES_PILOT_ENDPOINT` 为对应服务根地址。开启 Holmes HTTP 鉴权时，从 Secret 注入 `HOLMES_PILOT_API_KEY`，Wiki 使用 `HOLMES_WIKI_API_KEY`。这些凭据用于 Portal 到 Holmes 的 HTTP 鉴权。智谱 API Key 仍由 Holmes 的模型 Secret 提供。

既有 `HOLMES_BINDINGS_FILE` 部署绑定继续兼容，可用于按范围配置各自的只读取证工具、凭据和独立 Holmes 地址。每个 Holmes 实例使用独立命名空间，Chart 的 Service 通过 `app: holmes` 选择 Pod。Wiki 实例仅接收 Portal 已授权的发布章节，关闭外部查询、MCP 和执行工具。使用现有 PVC 保留 Portal SQLite，备份时一并保留数据库。

#### 知识问答复用 holmes-pilot

在现有 Helm Release 上部署包含 Wiki 专用入口的派生镜像。镜像基于 Holmes 0.48.0，在原有服务进程内提供 `GET /api/wiki/capabilities` 和 `POST /api/wiki/answer`。诊断继续使用原路径。新安装使用以下共享配置。旧部署在 API 中缺省使用 `dedicated`，可分阶段切换。

1. 构建并推送镜像。以下镜像仓库是示例，替换为实际可写入且集群可拉取的地址。

   ```bash
   nerdctl build -t registry.example.com/ops/holmes-pilot:0.48.0-wiki.1 deploy/holmes-pilot
   nerdctl push registry.example.com/ops/holmes-pilot:0.48.0-wiki.1
   ```

2. 在现有 `holmes-values.yaml` 设置 `registry: registry.example.com` 与 `image: ops/holmes-pilot:0.48.0-wiki.1`。沿用模型目录与数据源配置。共享 Wiki 入口要求 `HOLMES_API_KEY`。将该值通过现有 `additionalEnvVars` 从 Secret 注入，API Deployment 通过 `HOLMES_PILOT_API_KEY` 引用同值。两侧 Secret 按各自命名空间维护。先为已有 pilot 调用方补齐此凭据，包括直接指向 pilot 的文件绑定，再开启 Holmes 全局 HTTP 鉴权。

   ```bash
   helm upgrade holmes-pilot robusta/holmes --version 0.48.0 \
     -n holmes-pilot -f holmes-values.yaml --atomic --timeout 5m
   kubectl -n holmes-pilot rollout status deployment/holmes-pilot-holmes --timeout=180s
   kubectl -n holmes-pilot exec deployment/holmes-pilot-holmes -- \
     sh -c 'curl -fsS --max-time 5 -H "X-API-Key: $HOLMES_API_KEY" http://127.0.0.1:5050/api/wiki/capabilities'
   ```

   确认所有 pilot 副本运行新镜像，能力响应为 `{"version":1,"textOnly":true}`。如需切换原有 Wiki 连接，核对 pilot 提供与独立实例等价的默认、生效和回滚模型别名。保持现有 NetworkPolicy，Wiki 路径只由 Portal API 在集群内访问。

3. 切换 Portal。GitOps 环境同步修改 API Deployment 声明。首次配置在 **AI 服务 → AI 服务配置 → 新增范围绑定 → 知识问答** 发现模型后保存。已有绑定直接重新核验，并核对生效档位。文件方式的固定 Wiki 绑定仅切换服务地址与服务凭据，继续使用原范围和模型设置。

   ```bash
   kubectl -n kube-aiops-system set env deployment/kube-aiops-api HOLMES_WIKI_MODE=pilot
   kubectl -n kube-aiops-system rollout status deployment/kube-aiops-api --timeout=180s
   ```

4. 对比不同权限账号的问答和引用，验证模型不可用时仍可检索及阅读有权限的知识。

   ```bash
   kubectl -n kube-aiops-system set env deployment/kube-aiops-api HOLMES_WIKI_MODE=dedicated
   kubectl -n kube-aiops-system rollout status deployment/kube-aiops-api --timeout=180s
   ```

#### 配置独立的 Wiki Holmes 服务

使用 `HOLMES_WIKI_MODE=dedicated` 兼容旧部署时，如出现「请先配置独立的 Wiki Holmes 服务」，先部署独立实例，再把它的 Service 根地址写入 **kube-aiops-api** Deployment 的 `HOLMES_WIKI_ENDPOINT`。这个变量为空，或地址与诊断试点的 `HOLMES_PILOT_ENDPOINT` 一致时，Portal 会拒绝知识问答的模型发现。

以下继续以 Holmes 0.48.0 和智谱 `glm-5.2` 为例。复用第 1 步的 `holmes-prerequisites.yaml`，在 Wiki 命名空间内创建专用 ServiceAccount 和仅允许 Portal API 访问的入站策略。

```bash
kubectl create namespace holmes-wiki --dry-run=client -o yaml | kubectl apply -f -
kubectl -n holmes-wiki apply -f holmes-prerequisites.yaml
kubectl -n holmes-wiki create secret generic holmes-model
kubectl -n holmes-wiki edit secret holmes-model
```

在 Secret 顶层加入 `stringData.api-key`，使用智谱 API Key。Secret 已存在时直接编辑。将下列配置保存为 `holmes-wiki-values.yaml`。

```yaml
createServiceAccount: false
customServiceAccountName: holmes-model-only
k8sRBAC: false
enableTelemetry: false
mcp_servers: {}
toolsets:
  kubernetes/core: {enabled: false}
  kubernetes/logs: {enabled: false}
  robusta: {enabled: false}
  internet: {enabled: false}
  prometheus/metrics: {enabled: false}
  skills: {enabled: false}
  connectivity_check: {enabled: false}
  bash: {enabled: false}
additionalEnvVars:
  - name: ZHIPU_API_KEY
    valueFrom:
      secretKeyRef:
        name: holmes-model
        key: api-key
modelList:
  accurate-model:
    model: openai/glm-5.2
    api_base: https://open.bigmodel.cn/api/paas/v4
    api_key: envRef:ZHIPU_API_KEY
```

```bash
helm repo add robusta https://robusta-charts.storage.googleapis.com
helm repo update robusta
helm upgrade --install holmes-wiki robusta/holmes --version 0.48.0 \
  -n holmes-wiki -f holmes-wiki-values.yaml --atomic --timeout 5m
kubectl -n holmes-wiki rollout status deployment/holmes-wiki-holmes --timeout=180s
kubectl -n holmes-wiki get svc,endpointslice
kubectl -n holmes-wiki exec deployment/holmes-wiki-holmes -- \
  curl -fsS --max-time 5 http://127.0.0.1:5050/api/model
kubectl -n holmes-wiki exec deployment/holmes-wiki-holmes -- \
  curl -fsS --max-time 45 http://127.0.0.1:5050/api/chat \
  -H 'Content-Type: application/json' \
  -d '{"ask":"请只回复 OK","model":"accurate-model"}'
kubectl -n kube-aiops-system set env deployment/kube-aiops-api \
  HOLMES_WIKI_ENDPOINT=http://holmes-wiki-holmes.holmes-wiki.svc:80
kubectl -n kube-aiops-system rollout status deployment/kube-aiops-api --timeout=180s
```

这套示例使用集群内 Service 和入站 NetworkPolicy。如果 Wiki Holmes 前置了 HTTP 鉴权，将代理所需的 `X-API-Key` 从 Secret 注入 API 的 `HOLMES_WIKI_API_KEY`。该密钥用于 Portal 访问 Wiki Holmes。智谱密钥由 Wiki Holmes Pod 的 `holmes-model` Secret 提供。

若使用 GitOps，将上述 API 环境变量一并写入声明式部署配置。API 更新完成后，进入 **AI 服务 → AI 服务配置 → 新增范围绑定 → 知识问答 → 发现模型**，选择 `accurate-model` 并保存。Portal 使用固定范围 `wiki / published-excerpts`。随后使用有问答权限的账号，在运维知识库针对一篇可见的已发布文档发起问答并检查引用。

### 4. 在诊断页面验收

给试点账号授予目标范围的数据源读取权限和 `diagnosis.health.investigate`。打开 **诊断总览 → 告警详情 → AI 深度调查**，确认返回分析结果。对比启用前后总览的相同筛选条件，统计和最近诊断仍来自原数据源。

Zabbix、Alertmanager 和已绑定的 Webhook 健康告警调查默认等待 Holmes 45 秒，可在 AI 服务 → AI 服务配置 → 调查超时设置中配置 5–120 秒。[API HTTPRoute](../deploy/api/httproute.yaml) 为 `/api/v1/diagnostics/health/` 的 POST 请求配置 130 秒后端时限与 135 秒请求时限。若域名由前置 NGINX 代理，为此路径设置至少 140 秒的 `proxy_read_timeout`，或保证其覆盖所选同步时限及处理余量。

**Zabbix 一键分析（事件 RCA）** 使用持久化后台任务，与上述同步健康告警调查区分：默认共享并发 4（每实例）、槽位等待 10 秒、Holmes HTTP 请求 120 秒、整体任务 150 秒、租约 180 秒。全部可在管理后台修改，已运行任务保留原修订。入口请求仍立即返回 202，无需加长 Portal 的同步 HTTPRoute 超时；需核对 Holmes 前置代理和上游模型的实际请求时限是否覆盖所选后台模型时限。内置统一模型网关仍有独立的 42 秒转发和 18 秒首包限制。若失败，在事件 RCA 的运行记录获取运行 ID，结合 Portal API 结构化日志 `diagnostic RCA model failed`（`error_code`、`upstream_status`、`elapsed_ms`）及对应 Holmes 日志定位；`model_timeout` 表示模型或网关超时，`model_auth_failed` 需核对 Portal 到 Holmes 的鉴权，`model_request_rejected` 需核对请求参数和结构化输出能力。不要把密钥或完整原始日志写入工单。修复服务后在原任务显式重试；指标过期则先补采。


在 **AI 服务 → AI 技能** 上传 SKILL.md，或从已发布的排障手册转化并提交审核。由另一位管理员审核通过后，匹配范围的调查会使用该技能作为参考。

### 5. 排错与回滚

```bash
kubectl -n holmes-pilot get pods,svc,endpointslice
kubectl -n holmes-pilot logs deployment/holmes-pilot-holmes --since=10m --tail=100
kubectl -n kube-aiops-system logs deployment/kube-aiops-api --since=10m --tail=100
```

| 现象 | 检查 |
| --- | --- |
| Holmes 容器未就绪 | 用 `kubectl -n holmes-pilot get events --sort-by=.lastTimestamp` 查看镜像拉取和 Secret 挂载错误。 |
| 试点服务已就绪，尚无数据范围绑定 | 在页面为目标数据源新增范围绑定，再检查告警命名空间是否精确一致。 |
| Portal 显示试点服务不可达或未就绪 | 检查 API 到 Holmes Service 的 DNS 和网络策略。如 Helm release 或命名空间有变动，核对 `HOLMES_PILOT_ENDPOINT`。 |
| 服务已就绪，但发现模型失败 | `/readyz` 与 `/api/model` 独立。Holmes 0.48.0 可返回字符串编码的模型数组，需使用兼容此格式的 Portal API。HTTP 401/403 时检查 Portal 到 Holmes 的 HTTP 鉴权密钥。模型列表为空时检查 Helm 的 `modelList` 及 Holmes 日志。 |
| `HOLMES_SCOPE_UNCONFIGURED` | 对照页面绑定中的来源 ID、环境、业务、集群和命名空间，确认范围已启用。 |
| `HOLMES_CHAT_AUTH_FAILED` | 核对 Portal 到 Holmes 的 HTTP 鉴权密钥。Holmes 调用模型供应商的凭据从 Holmes 模型 Secret 排查。 |
| `HOLMES_CHAT_CONNECT_FAILED`、`HOLMES_CHAT_ENDPOINT_INVALID` 或 `HOLMES_CHAT_ROUTE_NOT_FOUND` | 核对服务根地址、DNS、TLS、NetworkPolicy 和 `POST /api/chat` 路由。 |
| `HOLMES_CHAT_TIMEOUT` 或入口 HTTP 504 | 用 Portal API 的 `health alert investigation` 日志核对 `elapsed_ms` 与 `upstream_status`。入口 504 缺少 Portal 错误码时，检查 Gateway 和前置代理时限。 |
| `HOLMES_CHAT_UPSTREAM_ERROR` 或 `HOLMES_CHAT_INVALID_RESPONSE` | 按同一时间点查看 Holmes 日志，检查已发布的深度模型别名、模型供应商凭据及响应。 |
| `HOLMES_UNAVAILABLE` | 在 Portal API 日志检查范围配置和调查失败记录。 |
| 账号无法发起调查 | 核对数据源读取权限和 `diagnosis.health.investigate` 的范围。 |

暂停时在连接编辑页勾选「暂停此范围的 Holmes 调用」，保存草稿并发布。RCA 与知识问答不会转发到其他模型，告警和已生成的结论仍可查看。

## 排查与清理

Portal API 的应用日志使用 UTC+8，JSON 的 `time` 字段包含 `+08:00`，可直接与页面上的诊断时间对照。此设置只作用于日志记录时间，业务时间字段沿用各自的数据格式。

Web 镜像为 NGINX 设置 `TZ=Asia/Shanghai` 并包含时区数据。更新 Web 镜像后，`kubectl logs` 输出的 NGINX 访问日志时间应带 `+0800`。

| 现象 | 核对项 |
| --- | --- |
| 下载依赖失败 | 主机能否通过 HTTPS 访问 `go.dev`、`nodejs.org`、`dl.k8s.io`、`get.helm.sh` 及下载重定向地址。也可提前安装工具并加入 `PATH` |
| Helm 等待就绪，Pod 出现 `ErrImagePull` 或 `ImagePullBackOff` | 安装日志中的镜像引用、Pod 事件，以及 Pod 所在节点到对应仓库的连通性、TLS 和拉取凭据 |
| API 的 `/readyz` 返回 503 | 核对本地 Kubernetes API 地址配置、身份库连接和服务启动日志。节点采集错误在集群管理中单独排查。 |
| 页面打开但 API 返回 HTML 或 404 | 同源入口的 `/api/v1/` 转发路径和 API Service 端口 |
| LDAP 搜索密码或测试按钮未出现 | 检查 API 与 Web 是否来自同一源码版本。更新镜像后确认两个 Deployment 已就绪，再重新打开认证配置 |
| LDAP 配置无法保存 | 在浏览器 Network 检查 `PUT /api/v1/admin/ldap`。成功应返回 204，测试请求应返回 JSON。更换 LDAP 地址或搜索 DN 后重新填写密码，并确认 API 使用 SQLite 身份存储 |
| 证据来源为 `disabled` | 对应 `*_URL` 是否已设置 |
| 证据来源为 `partial` 或 `unavailable` | Pod 到上游的连通性、TLS、凭据、集群标签和查询窗口 |
| API 在生产模式退出 | 后端启动日志中的安全组合校验及可信认证、授权接入情况 |

清理 Portal 时，先下线两条专用 HTTPRoute，再删除本次发布的 Deployment、Service 和 NetworkPolicy。按发布清单核对资源归属后再删除；共享 Gateway、证书和其他系统的资源由平台维护。


## 配置 Webhook 告警源和 MCP

### Webhook 投递

在「资源管理 → 数据源管理 → 告警接入」新增 Webhook，选择环境和业务、模板及映射，再保存草稿。页面使用 Portal 当前入口生成 HTTPS 地址，现有 API HTTPRoute 的 `/api/v1` 前缀覆盖接收路由。将测试地址和一次性展示的测试凭据交给发送端，并通过 `Authorization: Bearer <测试凭据>` 发送 JSON。回到页面查询测试结果，确认当前修订通过后启用，再使用生产地址和生产凭据替换发送端配置。测试凭据有效期 30 分钟。生产凭据可轮换，轮换后需立即更新发送端。

使用 Alertmanager 时在 HTTP 客户端配置 Bearer 凭据，启用接收恢复通知，并核对 `fingerprint`、`startsAt` 和 `endsAt`。生产和测试地址分别使用不同凭据。入口应配置 TLS 和适当的流量限制。统计只包含平台成功归一的生产告警。

### 第三方模型接入与档位

该入口的代码基线是 `60bc554`（[PR #139](https://github.com/abchw517/kube-aiops/pull/139)）。上线时同时更新 Portal API 与 Web 镜像，核对 Deployment 对应的镜像版本和 rollout 状态。模型列表位于「AI 服务配置 → 第三方模型接入」。先建立目标范围绑定，再打开「测试并接入」。完成提供商测试、Holmes 部署和别名回读后，在「范围与模型」发布档位。


1. 在 Portal API Deployment 设置 `HOLMES_MODEL_ALLOWED_BASE_URLS`，以逗号分隔允许的 HTTPS Base URL。例如 `https://api.deepseek.com,https://open.bigmodel.cn/api/paas/v4`。按实际网络策略允许 Portal API 及目标 Holmes 连接这些地址。Portal API 的测试请求不会跟随重定向。
2. 在「AI 服务 → AI 服务配置」填写模型参数，选择已有范围，点击「测试并接入」。Portal 的测试凭据以密文保存在 SQLite，同目录的 `*.ai-model-credentials.key` 一并备份。
3. 从模型连接打开「部署配置」，将 `modelList` 与 `additionalEnvVars` 片段合并到目标 Holmes 的 Helm values，保留已有条目。按片段内的 Secret 名称和键，在目标 Holmes 命名空间配置相同的 API Key，再沿用该实例的 Helm 发布流程。
4. 回到 Portal 点击「检查 Holmes」。回读成功后，在目标范围配置快、深两个档位，保存草稿并确认发布。若目标实例尚未加载该别名，发布失败，原有档位继续运行。
5. 在「范围与模型」检查生效别名。如需撤回本次变更，使用「回滚」预览并发布上一次生效的组合。删除 Portal 连接后，目标 Helm 配置仍由其部署流程维护，移除时须核对共享实例上的其他范围。

<a id="model-gateway"></a>

### 可选内部模型网关

默认关闭。原有 Holmes 直连不经过此网关，也不参与网关统计、路由、缓存或密钥轮询。先备份当前 Helm values、Secret、SQLite 及同目录凭据加密文件，保留直连回退版本。以下设置应用于 Portal API，各副本应一致。

| 配置 | 用途 |
| --- | --- |
| `HOLMES_GATEWAY_BASE_URL` | 内部 HTTPS 入口，例如 `https://portal-api.example.internal/api/v1/model-gateway/v1`。域名应受信任，仅允许受控的 Holmes 和 API 测活流量访问。不要把它再登记为上游。 |
| `HOLMES_GATEWAY_TOKENS` | 从 Secret 注入 JSON 对象，键为已登记的完整别名，每个值使用独立随机服务令牌，至少 32 个字符，无空白。任意重复或无效令牌会使配置失效。 |
| `HOLMES_MODEL_ALLOWED_BASE_URLS` | 提供商和向量服务的 HTTPS Base URL 精确清单，逗号分隔。 |
| `HOLMES_GATEWAY_PRIVATE_BASE_URLS` | 上述清单中经运维确认的内网地址。配合 DNS、TLS 与网络出站策略限制实际可达范围。 |
| `HOLMES_GATEWAY_PUBLIC_ALIASES` | 可将普通请求交给外部模型的入口别名，英文逗号分隔，不加空格。默认留空，所有流量执行 P1。 |
| `HOLMES_GATEWAY_EMBEDDING_BASE`、`HOLMES_GATEWAY_EMBEDDING_MODEL`、`HOLMES_GATEWAY_EMBEDDING_TOKEN` | 可选。前两项指定内网向量服务和模型，网关追加 `/embeddings`。需要认证时用 Secret 提供最后一项。 |

1. 在第三方模型接入页建立连接。按登记别名注入令牌，在网关设置启用后导出新 Helm 片段。将对应服务令牌写入目标命名空间同名 Secret 的 `gateway-token` 键。不要将提供商 API Key 用作服务令牌。导出只生成引用。使用共享 Holmes 时，禁止其他租户任意指定别名或透传自定义请求头。
2. 应用配置并回读别名。按精确范围配置 P1 内网模型，必要时增加 P2–P999 主备规则，先演练再发布档位。未选内网目标时 P1 直接拦截。Java 证据、非普通分级和匹配敏感特征的内容强制走 P1。规则检测只能识别部分敏感特征，不能替代上游脱敏。可信调用方可用 `X-Data-Classification: sensitive` 强制内网。
3. 对已生效入口执行网关测活，会消耗少量推理额度。核对业务实际流量计数、服务端日志与网络策略。回读别名只能证明别名已加载，无法证明请求已切换到网关。每实例最多 16 个并发推理，单请求预算 42 秒。401、403、429 使当前提供商密钥暂时退出轮询。主模型异常可按规则切换一次，流已输出后禁止重放。
4. 语义缓存只用于普通非流式 Wiki 问答，跳过工具及结构化输出。可信适配层须清除外部同名头并写入 `X-Holmes-Subject`、`X-Holmes-ACL-Version`、`X-Holmes-Knowledge-Version`。缺少任一标识或向量服务不可用时直接推理。范围、模型、配置版本及上下文参与隔离。缓存最多 128 项，有效期 5 分钟。缓存、冷却、轮询和统计均为进程内状态，重启后重置。
5. 回退先在 Holmes 恢复原直连版本和对应 Secret，核对档位和调用路径后再关闭网关并回收令牌。敏感范围只允许回到已验证的内网直连，否则保持暂停。停用网关会拒绝仍经网关的请求。

### MCP 目标登记

由平台运维在 kube-aiops API 部署中设置 `HOLMES_MCP_TARGETS`。每条目标明确所属运行时、环境、业务以及只读工具名。示例使用保留演示域名。

```json
[
  {
    "id": "grafana-ops-reader",
    "url": "https://mcp.example.test/mcp",
    "runtime": "holmes-ops-readonly",
    "environmentId": "production",
    "businessId": "ops",
    "tokenEnv": "HOLMES_MCP_TOKEN_GRAFANA",
    "allowedTools": ["list_dashboards", "get_dashboard"]
  }
]
```

将所需令牌通过部署 Secret 注入 API 及目标 Holmes 实例。页面执行 MCP 握手与工具发现，只有部署名单内且远端声明只读的工具可选择。页面生成的 JSON 文档兼容 YAML，应合并其中的 `mcp_servers` 条目到对应隔离 Holmes 实例的工具集配置文件，再应用 Helm 配置或由授权部署流程触发工具集重载。Portal 将客户端修订标为「待部署」。启停配置应用后由运维核对工具清单及实际范围。删除连接前须先部署停用版本，并确认目标 Holmes 已停用该连接。Wiki 专用 Holmes 不使用这些诊断连接。


### 配置客户端的内置目录与自定义来源

在 Portal API Deployment 设置 `HOLMES_MCP_RUNTIMES`。每个实例的 `scopes` 必须等于该 Holmes 实例实际隔离的环境和业务范围。`builtin` 仅登记已确认启用的原生数据源；目录变化后更新部署配置。自定义连接只能探测 `origins` 中允许的来源，并从 `allowedTools` 与远端只读工具的交集选择。内网路由按平台的出站策略开放。Bearer 使用 HTTPS，令牌环境变量通过 Secret 同时提供给探测和运行时。

```json
[
  {
    "id": "holmes-ops-readonly",
    "scopes": [
      {"environmentId": "production", "businessId": "ops"},
      {"environmentId": "staging", "businessId": "ops"}
    ],
    "builtin": [{"id": "prometheus", "name": "Prometheus"}],
    "origins": ["https://mcp.example.test"],
    "allowedTools": ["list_dashboards", "get_dashboard"]
  }
]
```

在「AI 服务 → MCP 客户端 → 新增客户端连接」选择内置数据源或第三方 MCP Server。内置引用不会覆盖现有 Holmes 配置。第三方选择 Streamable HTTP 或 Legacy SSE，完成发现后选定工具，核对所选范围并把输出的配置合并到同名目标实例。Legacy SSE 的 POST 地址必须与连接地址同源。仅提供 stdio 的服务可先通过远程网关开放 HTTP 接入。原有 `HOLMES_MCP_TARGETS` 仍可通过「从已登记目标连接」使用。

### 发布 MCP 服务端

通过现有 Portal HTTPS 入口开放 `/api/v1/mcp`，沿用 API HTTPRoute 的 `/api/v1` 路径。服务端初始停用。在「AI 服务 → MCP 服务端」选定并发布只读工具，启用服务，再为外部客户端签发限定环境、业务、工具和有效期的 Bearer 令牌。复制接入地址，将刚签发的令牌存入客户端凭据存储；令牌仅在签发时返回。

使用「测试连接」执行初始化、鉴权和工具列表读取。额外使用实际外部客户端验证只读查询。令牌撤销或服务停用后，后续 HTTP 请求重新检查状态。外部客户端可以看到其令牌允许且当前发布的工具。初版使用 Streamable HTTP 的无会话 JSON 响应。

### 升级核对

- 同步发布 API 和 Web 镜像，确认 API 使用现有 SQLite 持久卷并成功启动。已有 Holmes 文件绑定和 Portal 范围绑定继续可读。
- Webhook 使用单独的测试地址验收当前草稿；生产地址收到 Alertmanager 触发及恢复通知后，从诊断总览核对来源、范围和统计。Webhook 与轮询当前分别计数。
- 验证 MCP 待部署配置已加载到指定实例，再检查诊断侧实际工具与范围。目录中暂只支持草稿的证据连接需按供应商部署要求进一步联调。

## 启用 Java 运行时会话试点

Java 运行时实例发现使用集群目录的只读连接。执行目标和凭据通过控制台配置。以下示例以 `java-runtime-lab` 为目标命名空间。

1. 在「资源管理 → Kubernetes 集群管理」登记 Kubernetes HTTPS 直连地址与 CA，并在「命名空间归属」为目标命名空间分配业务线。
2. 在「诊断控制台 → Java Runtime → 运行策略」选择集群与命名空间，配置、核验并启用执行器。按职责使用已获授权的继承身份或录入专用 ServiceAccount Token。
3. 在同页发布已登记镜像，或选择「登记并发布」，按需设置会话策略。发布完成即生效，可使用「刷新状态」查看结果。现有 API 实例在后续请求读取新配置。新增控制台配置无需挂载目标 Token 或 CA，也无需配置目标集群和命名空间环境变量。

旧版部署变量仅用于兼容已有配置与存量会话。切换旧范围时，先结束旧会话并确认清理，再保存控制台执行器。完成核对后可清理对应环境变量和旧凭据挂载。

新会话默认使用认证 Arthas 通道。受管执行器和镜像均通过控制台配置。旧部署执行器继续处理历史会话清理。旧协议仅用于回收已持久化的历史会话。

为目标命名空间配置业务线后，进入「系统管理 → 权限管理」在 JVM 命名空间范围绑定角色。操作员需要查看 JVM、读取本人会话和发起诊断权限。按职责授予执行命令、结束本人会话和查看 JVM 操作记录等权限。原先缺少命名空间或业务线的 JVM 权限需重新授权。

```bash
kubectl create namespace java-runtime-lab
kubectl apply -f deploy/examples/java-runtime/runtime-rbac.yaml
kubectl auth can-i patch pods --subresource=ephemeralcontainers -n java-runtime-lab --as=system:serviceaccount:kube-aiops-system:kube-aiops-java-runtime
kubectl auth can-i get pods --subresource=exec -n java-runtime-lab --as=system:serviceaccount:kube-aiops-system:kube-aiops-java-runtime
kubectl auth can-i create pods --subresource=exec -n java-runtime-lab --as=system:serviceaccount:kube-aiops-system:kube-aiops-java-runtime
```

在项目根目录使用内网 Harbor 的 Rocky Linux 9.8 / JDK 21.0.3 基础镜像构建。构建节点需要访问 Harbor 和 GitHub Release，Arthas 4.3.4 在构建阶段下载并解包。

```bash
nerdctl build --build-arg DEBUG_BASE_IMAGE=mharbor-cs.cloud.kemai.cn/public/rockylinux:9.8-jdk21.0.3 -t mharbor-cs.cloud.kemai.cn/public/arthas-debug:4.3.4-secure-session deploy/arthas-debug
nerdctl push mharbor-cs.cloud.kemai.cn/public/arthas-debug:4.3.4-secure-session
nerdctl run --rm -v "$(pwd)/tests/arthas-secure-image-smoke.sh:/smoke.sh:ro" --entrypoint /bin/sh mharbor-cs.cloud.kemai.cn/public/arthas-debug:4.3.4-secure-session /smoke.sh
```

从 Harbor 取得已推送产物的实际 digest，在运行策略的「Arthas 镜像」选择已登记制品发布，或使用「登记并发布」一次完成。发布成功后该范围的新会话直接使用生效版本。存量已发布记录无需再次登记。调试镜像由标准构建产物提供会话鉴权与独立到期清理。目标 JVM 需显式配置运行 UID，并允许同 UID 的 Attach 和目标临时目录访问。以下命令仅用于维护仍使用旧版挂载方式的实验室实例。

```bash
kubectl -n kube-aiops-system create token kube-aiops-java-runtime --duration=1h | kubectl -n kube-aiops-system create secret generic kube-aiops-java-runtime-token --from-file=token=/dev/stdin --dry-run=client -o yaml | kubectl apply -f -
kubectl -n kube-aiops-system patch deployment kube-aiops-api --type=strategic --patch-file deploy/examples/java-runtime/api-runtime.patch
kubectl -n kube-aiops-system rollout status deployment/kube-aiops-api
```

试点部署使用单个 Portal API 实例和持久化 SQLite，替换实例时由新实例恢复未完成会话的清理。使用专用凭据的实际有效期安排轮换。会话工作台的模板经 Kubernetes WebSocket Exec 在目标 Pod 内访问 Arthas 回环监听。记录目标身份、进入 ACTIVE 的时间、实际模板输出和清理后的 `ephemeralContainerStatuses`。如果会话持续在 STOPPING，先核对同一 Pod UID 下的调试容器与 Agent 状态、运行时凭据以及 API 连通性。

### 兼容旧版部署绑定

默认运行时执行器绑定内部 ID `local`。如需在资源目录中已启用的直连集群（例如 `dev`）执行诊断，在 Portal API 部署中配置以下选项。该部署的执行器绑定一个集群 ID：

| 环境变量 | 示例与要求 |
| --- | --- |
| `JAVA_RUNTIME_CLUSTER_ID` | `dev`，与集群目录 ID 一致。 |
| `JAVA_RUNTIME_API_URL` | `https://dev-kubernetes.example.com:6443`，须匹配该集群的 Kubernetes 直连地址。 |
| `JAVA_RUNTIME_CA_FILE` | `/var/run/kube-aiops/java-runtime/dev-ca.pem`，挂载目标集群的 CA。 |
| `JAVA_RUNTIME_TOKEN_FILE` | `/var/run/kube-aiops/java-runtime/dev-token`，挂载该集群的专用诊断 ServiceAccount 凭据文件。 |
| `JAVA_RUNTIME_NAMESPACES` | `dev-base`，多个命名空间用逗号分隔。 |

切换绑定前先结束旧集群的活动诊断并确认完成清理。新会话同时校验直连接入、独立执行凭据、命名空间和现有执行安全门禁。目录地址变化或停用时停止接收新会话。运行策略的「范围能力」会给出具体原因。

### 配置 Arthas 调试镜像

在 CI 或隔离测试环境核实制品的签名、包版本与校验和、脚本、支持架构和 Attach 结果。取得完整的 `registry/repository@sha256:<digest>` 后，在「Java Runtime → 运行策略 → Arthas 调试镜像 → 镜像清单」登记，填写 Arthas、JDK 版本和架构。进入「发布配置」选定范围和镜像，填写说明即可发布。通过「版本历史」可回滚到同范围历史版本。

在系统管理中分配镜像登记权限，以及所需范围的镜像发布和回滚权限。版本生效顺序为命名空间、集群、全局及 `JAVA_RUNTIME_DEBUG_IMAGE`。诊断会话执行仍按现有执行连接、授权和安全门禁。

升级时使用同一版本的 Web 和 API，并沿用原 SQLite 数据文件。旧版 `JAVA_RUNTIME_APPROVED_IMAGE_CATALOG_FILE` 可在升级时保留一次。启动会将有效的旧清单导入 SQLite，保留已有登记。确认清单和生效版本后可移除旧环境变量及挂载。新部署直接在运行策略中登记镜像。

### 在页面配置诊断执行器

在「资源管理 → Kubernetes 集群管理」配置集群直连和命名空间归属。进入「诊断控制台 → Java Runtime → 运行策略」，选择目标范围后打开「诊断执行器」。默认继承集群连接身份，可直接保存或先核验。权限不足时切换到自定义模式，录入目标范围的专用 ServiceAccount Token。重新启用或轮换凭据时会再次核验。备份身份 SQLite 数据与同目录的集群凭据密钥。

核验失败时，按页面提示排查。接入方式不支持直连时，检查登记的 API 地址及认证配置。提示缺少权限时，用执行器所选的身份对目标命名空间核对权限。继承身份以集群登记的实际凭据为准。若该凭据用于只读采集，可以切换到专用诊断 ServiceAccount。

在已配置执行身份的 kubeconfig 上，以下命令示例核对 `dev-base`。使用自定义身份时切换到该身份对应的配置。

```bash
kubectl auth whoami
kubectl -n dev-base auth can-i get pods
kubectl -n dev-base auth can-i patch pods --subresource=ephemeralcontainers
kubectl -n dev-base auth can-i get pods --subresource=exec
kubectl -n dev-base auth can-i create pods --subresource=exec
```

页面配置、核验和生效均可在线完成。新会话使用范围授权、已核验执行器和已发布镜像。Arthas 仅监听目标 Pod 的回环地址，目标 JVM 按会话到期时间关闭该监听。平台同时保留会话清理和恢复检查。凭据轮换或变更 API 地址前先结束活动会话并确认清理。进程重启后，清理会复核原会话的 API 地址、CA 和执行身份，无法确认时保持待清理状态。

### Java 会话证据调查

从「运行策略 → Java 证据调查」进入现有 AI 服务的范围绑定，按已归属的集群和命名空间选择共享 Holmes 返回的模型。Java 使用现有 Holmes Pilot 的连接与凭据。服务端需要报告零启用工具集、空 MCP 列表和零 Runbook。「发现模型」只读取模型别名。Portal 在保存 Java 绑定及发起调查时核验共享服务，未通过时阻止启用 Java 调查，并在保存绑定时显示未通过的检查项。

在管理机上运行以下只读检查。如下命令适用于未启用 Holmes HTTP 鉴权的部署。已启用鉴权时，用部署侧提供的凭据进行同一检查。

```bash
kubectl -n holmes-pilot exec deployment/holmes-pilot-holmes -- \
  curl -fsS --max-time 5 'http://127.0.0.1:5050/api/info?detail=full'
```

核对 `toolsets_summary.enabled`、`toolsets`、`mcp_servers` 和 `runbooks_count`。绑定失败会在可用时显示启用的工具集名称。可在管理机上将上述输出交给 `jq -r '.toolsets[] | select(.enabled == true or ((.status // "") | ascii_downcase) == "enabled") | .name'` 核对名称。如果与 Portal 看到的结果不同，核对其配置的服务地址、路由与副本配置。变更 Holmes 全局工具配置前，先核对告警调查和已连接数据源的依赖。

#### 共享 Holmes 报告 core_investigation 和 skills 已启用

当启用工具集为 `core_investigation`、`skills`，且 MCP 和 Runbook 均为 0 时，先核对其他调查是否依赖这两个工具集。它们用于调查任务规划和技能读取。确认此 Pilot 可以作为无工具服务使用后，把以下两项合并到当前发布使用的 `holmes-values.yaml` 的现有 `toolsets` 节点。若使用 Helmfile 或 GitOps 管理发布，在对应配置源中应用同一变更。

```yaml
toolsets:
  core_investigation:
    enabled: false
  skills:
    enabled: false
```

对于直接用 Helm 管理的现有 `holmes-pilot` 0.48.0 发布，也可保留原发布值并只覆盖这两项。

```bash
helm upgrade holmes-pilot robusta/holmes --version 0.48.0 \
  -n holmes-pilot --reuse-values \
  --set toolsets.core_investigation.enabled=false \
  --set toolsets.skills.enabled=false --atomic --timeout 5m

kubectl -n holmes-pilot rollout status deployment/holmes-pilot-holmes --timeout=180s

kubectl -n holmes-pilot exec deployment/holmes-pilot-holmes -- \
  curl -fsS --max-time 5 'http://127.0.0.1:5050/api/info?detail=full' \
  | jq '{enabled: .toolsets_summary.enabled, listed_enabled: [.toolsets[] | select(.enabled == true or ((.status // "") | ascii_downcase) == "enabled") | .name], mcp_servers, runbooks_count}'
```

确认返回 `enabled: 0`、`listed_enabled: []`、`mcp_servers: []` 和 `runbooks_count: 0` 后，重新保存 Java 范围绑定。若仍显示启用，检查实际被 API 调用的 Holmes Service 及其 Pod 加载的工具集配置。若其他调查必须继续使用这两个工具集，当前共享 Pilot 配置仍会被 Java 隔离检查拦截。

为调查账号授予目标命名空间的实例、会话和调查权限。已存在的 Java 会话可以勾选快照发起调查，并核对分析引用。调查默认 45 秒，与同步模型请求策略联动（证据到期可能更早结束）。Portal 前方有代理时，保证请求时限覆盖所选同步时限及处理余量；为支持最大 120 秒配置，建议 140 秒。

### 从 Alertmanager 告警进入 Java 运行时诊断

在诊断控制台接入目标范围的 Alertmanager 源。需要联动的告警规则应有意添加 `java_runtime_diagnostics: "true"`，并携带 `namespace`、`pod`、`pod_uid`、`container` 和 `container_id`。`pod_uid` 与 `container_id` 分别使用当前 Pod UID 和带运行时前缀的完整容器 ID，例如 `containerd://<id>`。集群取自 Portal 数据源绑定。共享源仍先应用配置的集群标签过滤；只有名称而无法提供稳定身份的告警继续显示在总览。旧快照会在下一次同步后按新字段处理。

在诊断总览打开命中的活跃告警，核对并确认目标后进入会话。已有的 Java 执行范围、权限、PID 选择及清理规则继续适用。同步失败或最近同步记录超过两分钟时拒绝确认。确认请求在每个 API 进程滚动一分钟内最多六次，目标核对最多四个并发。

### 采集 Java 运行时指标

从 Secret 注入独立的 `JAVA_RUNTIME_METRICS_TOKEN`，使用 32–256 个可打印 ASCII 字符。Prometheus 使用同一密钥的挂载文件抓取内部 Service。公网 HTTPRoute 只转发 `/api/v1` 和 `/apidox`，部署时保持指标路径不进入公网路由。应在集群内限制指标采集到可信网络，按部署条件使用受控 TLS 链路。

```yaml
scrape_configs:
  - job_name: kube-aiops-java-runtime
    metrics_path: /internal/metrics/java-runtime
    authorization:
      type: Bearer
      credentials_file: /etc/prometheus/secrets/java-runtime/token
    static_configs:
      - targets: ["kube-aiops-api.kube-aiops-system.svc:8080"]
```

`kube_aiops_java_runtime_session_records` 按有限的状态标签统计 SQLite 保留的会话记录，终态值可随数据维护变化。另有最长 STOPPING 时间、已过期未结束会话数和未过期证据数。将[告警规则](../config/prometheus/java-runtime-rules.yaml)纳入 Prometheus 的 `rule_files`，部署前执行 `promtool check rules config/prometheus/java-runtime-rules.yaml`。

<a id="v3-rollout"></a>

## V3 增量部署与回退

本节描述本次开发分支的实现。企微自建应用回调及发起调查见 V3.1。通用写操作、自动变更和主库多写仍属于规划。首次启用前备份整个旧版数据卷和独立密钥，记录现网镜像摘要。新版检查工具需要 V3 表结构，不能用于升级前的旧库。继续使用单个 SQLite 写实例。先在隔离环境运行，API 升级完成后更新同一提交构建的 Web。旧 API 缺少 `alertInvestigations` 标记时，Web 隐藏一键分析按钮。

### P0　告警调查

1. 核对告警源绑定的环境、业务、集群、命名空间。Alertmanager 使用活动快照，失败或超过 180 秒未同步时停止建单。若带 Pod 标签，服务端核对对象。Webhook 使用启用来源的 firing 记录。没有确定对象时只按已授权命名空间采集，不推测 Pod。主机型 Zabbix 保留 AI 调查。
2. 赋予数据源读取、健康调查、故障创建和读取、证据读取与采集、RCA 读取和运行权限。另按职责分配复核、回执与知识发布权限。已有 `DIAGNOSTIC_INCIDENT_ENVIRONMENTS` 继续生效。新增 `DIAGNOSTIC_INVESTIGATION_BUSINESSES` 为空时沿用权限范围，灰度可填 `orders,payment`，临时关闭可填不匹配任何业务 ID 的 `!`。变更启动配置后重启。既有 RCA 队列与人工流程不受新入口开关影响。
3. 在“诊断控制台 → 告警中心”搜索、过滤并点“一键分析”。客户端只提交原始记录标识和发生时间。`POST /api/v1/diagnostics/investigations` 使用 Portal 会话、同源 Origin 与 `Idempotency-Key`，返回 202。再次请求同一发生周期、范围、资源会复用记录。不同请求复用同一个人请求键会返回冲突。`GET /api/v1/diagnostics/investigations/{id}` 查询任务与 runId。RCA 详情可查看调查 ID。
4. 调查使用 60 秒认领租约、30 秒采集预算，最多选取 12 条近 30 分钟内的指标、日志或 Kubernetes 事件，交给原有 Holmes 多候选队列。无证据、模型缺失、授权变化时停止，保留事件并提示原因。在详情手动补采，再发起新分析。评审和验证回执仍走原流程。只有验证通过才可按已验证案例沉淀，草稿仍要由知识负责人发布。

### P1　扩展工具与知识导入

可选启动项 `DIAGNOSTIC_BRIDGES_FILE` 指向只读挂载的 Secret JSON 文件。配置每个环境、业务、集群和命名空间下各类工具的单一 HTTPS 适配器。下例仅描述格式，不包含可用凭据。

```json
[{"scope":{"environmentId":"prod","businessId":"orders","clusterId":"ack-prod","namespace":"orders"},"kind":"queue","endpoint":"https://adapter.example.invalid/readonly/queue","bearer":"REPLACE_FROM_SECRET"}]
```

适配器接收 POST JSON，字段为 `scope,kind,resourceId,resource,anchor`。必须在适配器端再次校验授权范围。返回相同 scope 和 resourceId、固定的 metric、非负整数 value 及 RFC3339 observedAt。下面示例中的资源 ID 和时间由适配器按实际请求和观测生成。

```json
{"scope":{"environmentId":"prod","businessId":"orders","clusterId":"ack-prod","namespace":"orders"},"resourceId":"REQUEST_RESOURCE_ID","metric":"consumerLag","value":12,"observedAt":"2026-12-17T06:00:00Z"}
```

| kind | metric | 语义 |
| --- | --- | --- |
| trace | slowSpans | 慢调用数 |
| topology | impactedDependencies | 受影响依赖数 |
| database | waitingConnections | 等待连接数 |
| queue | consumerLag | 消费积压 |
| cache | blockedClients | 阻塞客户端数 |
| change | recentReleases | 近期发布次数 |

仅在用户发起且拥有采集权限的调查中读取。单次 3 秒、合计 4 秒、响应上限 8 KiB，拒绝重定向、未知字段、跨范围、未来或超过 30 分钟的值。失败标记本次不可用，其他证据保留。线索按 runId 固化，提供给 Holmes 辅助判断，不增加主证据分数。Arthas 私有快照与 MCP 直连见 V3.1。适配器需要由运维方部署并配置出口限制。

运维知识库继续支持 Markdown、TXT、DOCX 和原 `pages/next` 目录。新增自建 Wiki 导出格式如下，目录地址沿用现有 Basic Auth 与来源约束。

```json
{"format":"storage-v1","results":[{"id":"42","title":"队列排障","body":{"storage":{"value":"<p>核对消费延迟与发布窗口</p>"}},"_links":{"webui":"/pages/42"}}],"_links":{"next":""}}
```

每批最多 100 页、2 MiB，下一页需保持同源同路径。正文转换为纯文本并进入既有脱敏、候选与审核流程。不直接接收任意第三方产品 API，需由出口提供上述格式。

### P2　Agent、CLI 与 MCP

Agent 读完源告警后可跳转精确记录，写入动作在告警中心由用户确认。在“AI 服务 → MCP 服务端”启用并单独授权 `search_alerts_v2` 和 `get_investigation`。旧令牌不会自动获得新工具。只返回授权业务下的活动摘要或调查状态、候选支持度与回执状态。`partial=true` 表示结果被截断或来源不完整。旧 `list_alerts` 仍仅包含 Webhook。CLI 使用平台 HTTPS 根地址，令牌存储在受限文件中，成功输出 JSON。

```bash
go build -o .build/kube-aiops ./api/cmd/kube-aiops
export KUBE_AIOPS_URL=https://aiops.example.invalid
export KUBE_AIOPS_TOKEN_FILE=/run/secrets/aiops/mcp-token
.build/kube-aiops tools
.build/kube-aiops alerts active
.build/kube-aiops alerts list
.build/kube-aiops incidents list
.build/kube-aiops incidents get INCIDENT_ID
.build/kube-aiops investigations get INVESTIGATION_ID
```

### P3　通知与签收

“故障详情 → 通知与签收”显示最近 20 条。创建、RCA 完结（含失败）、方案复核和回执更新在原事务内写入站内记录。持有故障更新权限的人员可以签收。签收单独审计，保持故障和复核版本不变。仅在明确配置 `DIAGNOSTIC_WECOM_FILE` 时启用企微外发。将下列 JSON 通过 Secret 只读挂载，禁止提交真实地址。

```json
[{"scope":{"environmentId":"prod","businessId":"orders","clusterId":"ack-prod","namespace":"orders"},"endpoint":"https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=REPLACE_FROM_SECRET"}]
```

同一范围仅一个路由。只发送事件编号和阶段，无故障正文、模型结论与凭据。仅 HTTP 200 且 errcode 为 0 视为已受理。最多尝试三次，失败后等待 1、2 分钟。网络超时可能重复送达。关闭或轮换路由后旧队列不会发往新群。签收独立于外发，不能用作自动处置许可。其他渠道与企微应用回调见 V3.1。

### P4　SQLite 状态、备份与恢复演练

```bash
go build -o .build/kube-aiops-db ./api/cmd/kube-aiops-db
.build/kube-aiops-db status /data/portal.db
.build/kube-aiops-db backup /data/portal.db /backup/portal-v3.db
.build/kube-aiops-db verify /backup/portal-v3.db SHA256_FROM_BACKUP
.build/kube-aiops-db restore /backup/portal-v3.db SHA256_FROM_BACKUP /restore/portal-rehearsal.db
.build/kube-aiops-db status /restore/portal-rehearsal.db
```

使用实际路径及备份输出的 SHA-256。备份采用 SQLite VACUUM INTO，只读打开源库。确认目录存在且支持硬链接。目标必须为新文件。快照权限 0600，含敏感业务与账户数据，需加密保存，将摘要独立留存。工具检查完整性、外键、调查关联、队列及失败计数。单独备份密钥、挂载的文件与外部对象。验证时在隔离目录操作，恢复库首次启动前先阻断模型、通知和生产网络，核对 pending、sending、running 任务，避免向真实群重复发送。恢复命令只创建文件，不会切库。

**回退**　关闭新入口并停外发，等待任务收敛，记录仍在运行的 ID。停写并归档现状，配套回退 Web 和 API 镜像。若必须回退数据，先在隔离目录验证升级前快照和密钥并评估新增数据差异，经变更流程切换数据卷。不得让两个实例同时写入同一数据库。MySQL、PostgreSQL 当前只支持通知队列。主库替换仍需要单独迁移与回放测试。

<a id="v31"></a>

## V3.1 接入与上线检查

本轮保留 Portal 单写部署。以下连接均按需开启，未配置时不主动联系外部服务。环境变量指向只读挂载的 JSON 文件，禁止把真实密钥提交到仓库、原型或前端。变更后重启对应进程。示例中的 ID、工具名和密钥需替换。先在隔离环境验证，再按业务范围开放。

### 从事件 RCA 读取 Arthas 和 MCP 证据

进入「诊断控制台 → 事件 RCA」。针对 Pod，调查发起人在任务创建后 30 分钟内查看详情时，服务检查本人仍有效的已认证会话、业务授权、集群、命名空间、Pod UID 和容器 ID。必须保留会话读取和 Java 调查权限。只读取调查前 30 分钟内采集且未过期的 `jvm.info` 线程、死锁线程和已加载类数量。该路径不启动 Attach，不把个人数据写入共享快照、外部通知或模型评分。缺失时先核对原会话与采集时间。

在「AI 服务 → MCP 客户端」确认目标、传输方式、业务范围和只读工具。将平台连接器 ID 和工具名写入 `DIAGNOSTIC_BRIDGES_FILE`，同一范围同类工具只允许一项。与原有 HTTPS 方式二选一。以下示例展示如何处理返回嵌套对象和毫秒时间戳的服务。

```json
[{
  "scope":{"environmentId":"prod","businessId":"orders","clusterId":"ack-prod","namespace":"orders"},
  "kind":"database","connectorId":"orders-db","tool":"connection_waits",
  "profile":{
    "provider":"database","arguments":{"InstanceId":"resourceId","At":"anchorMillis"},
    "timeFormat":"unixMillis",
    "result":{"environmentId":"tags.env","businessId":"tags.biz","clusterId":"tags.cluster","namespace":"tags.ns","resourceId":"InstanceId","observedAt":"data.time","value":"data.count"}
  }
}]
```

- `provider` 支持 `aliyun`、`kunpeng`、`cmdb`、`database`、`middleware`、`custom`。它标明来源。工具名、只读声明和实际字段应按服务端 `tools/list` 及脱敏样本核对，示例不代表厂商固定接口。
- `arguments` 左侧是远端参数，右侧仅允许 environmentId、businessId、clusterId、namespace、resourceId、kind、name、anchor、anchorMillis。`result` 的七个字段全部必填，只接受对象内的点分路径。时间可选 rfc3339、unix、unixMillis。无映射时使用 V3 标准响应。
- 连接器启用、当前业务范围、工具授权和只读声明必须同时成立。服务调用 `tools/call`，接收结构化结果或单段 JSON 文本。映射前上限 64 KiB，转换后上限 8 KiB。结果所含范围和资源必须独立匹配，缺字段、非整数或过期时跳过。只接收 V3 列出的六类指标。此处不支持直接传 SQL、任意命令或数组表达式。若厂商缺少身份字段，需要可信适配服务核验补齐。

### 独立数据库 MCP 取证服务

镜像中的 `/kube-aiops-db-mcp` 仅提供一个只读工具 `database_lock_waiters`。每个实例固定一个受信业务范围和一个事件资源 ID。在诊断的目标数据库上使用独立监控账号，严禁与下方通知队列共用账号。服务不会执行迁移。启动时会实际运行一次监控查询，连接、权限或观测能力不满足时启动失败。

将以下 JSON 通过 `DIAGNOSTIC_DB_MCP_FILE` 传给独立进程。resourceId 必须使用目标事件接口实际返回的标识。token 使用独立随机数生成，至少 32 个字符。

```json
{"driver":"postgres","host":"orders-db.example.invalid","port":5432,"database":"orders","user":"monitor","password":"FROM_SECRET","scope":{"environmentId":"prod","businessId":"orders","clusterId":"ack-prod","namespace":"orders"},"resourceId":"REPLACE_WITH_INCIDENT_RESOURCE_ID","token":"REPLACE_WITH_UNIQUE_RANDOM_BEARER_TOKEN"}
```

1. PostgreSQL 使用 `pg_stat_activity` 统计当前数据库中等待 Lock 的客户端连接，需要 `pg_read_all_stats` 的可见性。MySQL 8.4 改为 `mysql` 与对应端口，启用 Performance Schema 并允许查询 `performance_schema.data_locks` 和 `data_lock_waits`，统计目标库正在等待数据锁的不同线程。两种指标的锁类型存在差异，仅作为排查线索。
2. 服务只监听 HTTPS 8443，挂载服务端证书和私钥，分别设置 `DB_MCP_TLS_CERT`、`DB_MCP_TLS_KEY`。用 NetworkPolicy 限制调用方和目标数据库，禁用自动挂载 ServiceAccount 令牌。数据库连接也校验 TLS。
3. 在原有 `HOLMES_MCP_TARGETS` 增加以下目标，使用部署中的真实运行时名。通过 Secret 将相同的 token 注入 API 的 `HOLMES_MCP_TOKEN_ORDERS_DB`。从已登记目标建立并测试客户端连接，只允许该工具。

```json
{"id":"orders-db-probe","url":"https://orders-db-probe.example.invalid:8443/mcp","runtime":"holmes-ops-readonly","environmentId":"prod","businessId":"orders","tokenEnv":"HOLMES_MCP_TOKEN_ORDERS_DB","allowedTools":["database_lock_waiters"]}
```

4. 在 `DIAGNOSTIC_BRIDGES_FILE` 使用下列条目替换同范围的 database 示例。无需 profile。连接器 ID 是平台保存连接后返回的 ID。工具只能返回当前值，不回放历史锁状态。故障期间应核对 observedAt，不能只凭一次等待计数认定根因。

```json
[{"scope":{"environmentId":"prod","businessId":"orders","clusterId":"ack-prod","namespace":"orders"},"kind":"database","connectorId":"REPLACE_WITH_CONNECTOR_ID","tool":"database_lock_waiters"}]
```

### 通过 CLI、MCP 或企微发起调查

1. 在「AI 服务 → MCP 服务端」发布 `search_alerts_v2`、`investigate_alert` 和 `get_investigation`，签发限定业务、环境与有效期的令牌。勾选发起调查时绑定非管理员账号 ID，该账号需要 V3 告警调查所列权限。原只读令牌不会自动获得写权限。令牌仅展示一次。
2. 从活动列表复制 source、sourceId、id、startedAt，保留原时间精度。对同一请求重试时复用 requestId。下面最后一个参数为请求键，实际时间以列表返回值为准。

```bash
go build -o .build/kube-aiops ./api/cmd/kube-aiops
export KUBE_AIOPS_URL=https://aiops.example.invalid
export KUBE_AIOPS_TOKEN_FILE=/run/secrets/aiops/mcp-token
.build/kube-aiops alerts active
.build/kube-aiops investigate webhook orders-source alert-241 2026-12-17T06:00:00Z ops-241-01
.build/kube-aiops investigations get INVESTIGATION_ID
```

MCP 客户端完成初始化后，可向 `/api/v1/mcp` 调用同一工具。它会创建或复用调查并可能消耗模型资源，不能代替人工审核、执行命令或发布知识。

```json
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"investigate_alert","arguments":{"source":"webhook","sourceId":"orders-source","id":"alert-241","occurrence":"2026-12-17T06:00:00Z","requestId":"ops-241-01"}}}
```

企业微信自建应用使用独立的 `DIAGNOSTIC_WECOM_BOT_FILE`，无需将群 Webhook 当作回调地址。示例的 encodingAESKey 留空，请在实际 Secret 中填写企微生成的 43 字符密钥。

```json
{"corpId":"ww-example","agentId":"100001","token":"REPLACE_FROM_SECRET","encodingAESKey":"","users":[{"userId":"user1","accountId":"operator-id","environmentId":"prod","businessId":"orders"}]}
```

在企微后台配置平台的 HTTPS `/api/v1/webhooks/wecom`。反向代理保留 GET 验证与 POST 密文 XML、原签名参数，避免记录回调正文和查询串。校验企业、应用、签名、时间和消息 ID，应用时钟须同步。当前仅支持已绑定账号私聊，输入「分析 告警ID」后，使用「进度 调查ID」获取状态、可用的候选原因、支持度和验证建议。按来源、授权范围和活动状态精确匹配。重复 ID 需补充来源和数据源。自建应用的 XML 回调、智能机器人长连接与固定群通知各用独立凭据。

### 企业微信智能机器人长连接试点

先在企微侧确认机器人可使用人员、试点群、长连接和主动回复能力。若客户端直接提示“不在可使用范围”，先核对企微授权和实际收件状态。未收到回调时平台无法受理消息。仅为一个 API 实例挂载只读 Secret，允许其访问 `wss://openws.work.weixin.qq.com`。保持 API 的 SQLite 数据卷持久化。当前单实例拥有连接，禁止两个进程争用同一机器人。

在 API 容器中设置 `DIAGNOSTIC_WECOM_AIBOT_FILE=/run/secrets/aiops/wecom-aibot.json`。文件格式如下。示例占位符无法直接启动，需要填写实际值。`storageKey` 使用独立生成的 32 字节随机值，经标准 Base64 编码，可用 `openssl rand -base64 32` 在受控终端生成。不要提交密钥、聊天内容或真实账号到代码库。

```json
{
  "botId": "replace-bot-id",
  "secret": "<企微智能机器人密钥>",
  "storageKey": "<32 字节密钥的 Base64 值>",
  "receive": false,
  "send": false,
  "users": [
    {"userId":"user1","accountId":"operator-id","environmentId":"prod","businessId":"orders"}
  ],
  "rooms": [
    {"chatId":"replace-chat-id","environmentId":"prod","businessId":"orders"}
  ],
  "textScopes": [
    {"environmentId":"prod","businessId":"orders","clusterId":"prod-east","namespace":"orders"}
  ]
}
```

1. 每个 userId 只能映射一个活动的非管理员平台账号及一组环境、业务。校验账号的告警来源、诊断创建和读取、取证、关联、RCA 运行及读取权限，并确认业务启用调查。群也须绑定相同范围。按需删除 rooms 或 textScopes 数组的内容。文本初判每个环境和业务只能指定一个已有集群和命名空间，使用该范围的 Holmes 事件分析绑定。
2. 默认群内只回通用提示。仅当管理员已核验群内所有成员可看该业务摘要时，才在对应群对象上添加 `summaryUntil`，值为带时区的 RFC3339 到期时间。成员变动须立即撤销授权并重启。系统未实时同步群成员。控制台详情始终需要登录。
3. 在试点范围打开 receive、send 并重启 API。进入 **AI 服务 → 企微机器人** 查看认证、收件、排队、投递与操作审计。已加载配置、已连接、企微已受理和用户已读是不同状态。仅开启 receive 仍会发起调查及模型调用。仅开启 send 可投递尚有效的待发结果。
4. 使用合成告警验证。私聊发送 `分析 zabbix:src:237` 或引用一条含 `Zabbix 事件 #237` 的文本并 @ 机器人，使用 `进度 调查ID` 查询。无唯一告警时按提示补来源。独立日志如 `GetConnectionTimeoutException` 仅提取预设症状，未配置合规范围时无 AI 初判。正文和引用分别限制 4096 字节，图片和附件不做识别。禁止在聊天中执行生产操作。
5. 消息进入 SQLite 后由有租约的工作进程处理。每分钟按用户、会话、业务、机器人分别限制为 10、40、80、120 条。触发限制或绑定不匹配时检查审计。明确的忙碌或配额错误最多自动尝试 3 次。未获确认须先核对原会话，管理员可在收件后 30 分钟内仅重发最终回复，累计不超过 5 次。重发再次校验权限与最新修订。
6. 关闭两个开关并重启可暂停长连接。更换存储密钥前先停止收件并排空任务，否则旧载荷将无法解密。启用任一企微入口时每分钟清理，智能机器人加密载荷 30 分钟后失效，收发件记录保留约 24 小时，操作审计另按平台策略保留。回退前备份 SQLite 和 Secret，保留现有调查，移除新环境变量并恢复旧 API 与 Web 版本。

### 通知路由与费用控制

`DIAGNOSTIC_CHANNELS_FILE` 为下列数组，每个完整范围每种渠道只支持一条路由。可按需删除未使用项。保留 `DIAGNOSTIC_WECOM_FILE` 的独立企微群机器人配置。

```json
[
 {"scope":{"environmentId":"prod","businessId":"orders","clusterId":"ack-prod","namespace":"orders"},"channel":"dingtalk","account":"ACCESS_TOKEN","secret":"SIGNING_SECRET"},
 {"scope":{"environmentId":"prod","businessId":"orders","clusterId":"ack-prod","namespace":"orders"},"channel":"email","host":"smtp.example.invalid:465","account":"robot","secret":"SMTP_PASSWORD","from":"robot@example.invalid","to":"duty@example.invalid"},
 {"scope":{"environmentId":"prod","businessId":"orders","clusterId":"ack-prod","namespace":"orders"},"channel":"sms","account":"TWILIO_ACCOUNT_SID","secret":"AUTH_TOKEN","from":"+12025550101","to":"+12025550102"},
 {"scope":{"environmentId":"prod","businessId":"orders","clusterId":"ack-prod","namespace":"orders"},"channel":"voice","account":"TWILIO_ACCOUNT_SID","secret":"AUTH_TOKEN","from":"+12025550101","to":"+12025550102"}
]
```

钉钉使用加签群机器人，邮件使用隐式 TLS SMTP 和 PLAIN。普通渠道按创建、RCA 结束、复核、回执阶段发送，最多尝试三次，可能重复。短信和语音使用 Twilio，号码采用 E.164，仅 P1 创建时尝试一次，超时后先核对供应商记录。语音只播报固定提醒。供应商受理、人员签收、故障恢复是三个独立状态。「故障详情 → 通知与签收」可核查各渠道，生产外发前应验证收件人、模板、地区支持与费用。

### MySQL 或 PostgreSQL 共享通知队列

先创建专用数据库，授予建表、建索引、查询与写入权限。API 与投递进程挂载相同的 `DIAGNOSTIC_RELAY_FILE` 和路由文件，数据库证书需匹配主机名。私有 CA 可通过 `SSL_CERT_FILE` 指向包含所需公有根证书的信任包。下面的密钥用 `openssl rand -base64 32` 独立生成，禁止与归档密钥共用。

```json
{"driver":"postgres","host":"db.example.invalid","port":5432,"database":"aiops","user":"delivery","password":"FROM_SECRET","namespace":"orders_prod","signingKey":"BASE64_32_BYTES"}
```

使用 MySQL 时改为 `"driver":"mysql"`、端口 3306，使用支持 SKIP LOCKED 的 InnoDB。两种驱动都校验 TLS。生产者写入 `aiops_delivery_v1` 的仅为投递 ID、路由摘要、事件编号、阶段、签名和调度字段。按部署使用独立 namespace。数据库不可用时启动失败，运行中中断时由本地事务队列保留待同步任务。

在 API 单副本上启用后，另行部署以下消费者。镜像必须来自本次构建。Secret 只含 relay.json 和 channels.json，若启用企微群须再挂载同一份 wecom.json 并配置 `DIAGNOSTIC_WECOM_FILE`。

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: kube-aiops-relay
spec:
  replicas: 2
  selector:
    matchLabels:
      app: kube-aiops-relay
  template:
    metadata:
      labels:
        app: kube-aiops-relay
    spec:
      automountServiceAccountToken: false
      securityContext:
        runAsNonRoot: true
        runAsUser: 65532
        runAsGroup: 65532
        fsGroup: 65532
        seccompProfile:
          type: RuntimeDefault
      containers:
        - name: relay
          image: registry.example.invalid/kube-aiops-api:v3.1
          command: ["/kube-aiops-relay"]
          securityContext:
            allowPrivilegeEscalation: false
            readOnlyRootFilesystem: true
            capabilities:
              drop: ["ALL"]
          env:
            - name: DIAGNOSTIC_RELAY_FILE
              value: /config/relay.json
            - name: DIAGNOSTIC_CHANNELS_FILE
              value: /config/channels.json
          volumeMounts:
            - name: config
              mountPath: /config
              readOnly: true
      volumes:
        - name: config
          secret:
            secretName: kube-aiops-delivery
            defaultMode: 0440
```

API 周期性核对范围并续发 30 秒许可。消费实例通过行锁和 45 秒租约认领，旧实例不能覆盖新实例回执。API 长时间中断时许可到期停止新发送。外部服务已经受理但本地尚未确认时，普通通知可能重复，不能承诺端到端恰好一次。

切换前先停新增通知并等旧队列清空。回退时先等 `pending/sending/delegated` 清零并备份两端，再停止消费者，移除 API 的共享队列配置并滚动重启。队列未清空时不要切换 namespace、签名密钥或直接回退。保留已完成记录以便核对恢复后的重复投递。按备份保留窗口另行制定历史表清理计划。

### 加密快照归档与隔离恢复

`KUBE_AIOPS_S3_FILE` 指向独立 Secret。使用支持 HTTPS、路径式寻址、SigV4 和条件写入的 S3 接口。提前创建专用桶，限制到 `kube-aiops/v1/` 前缀。可选 `sessionToken` 用于临时凭据。

```json
{"endpoint":"https://objects.example.invalid","region":"region-1","bucket":"ops-archive","accessKey":"ACCESS_KEY","secretKey":"SECRET_KEY","encryptionKey":"BASE64_32_BYTES"}
```

```bash
go build -o .build/kube-aiops-db ./api/cmd/kube-aiops-db
export KUBE_AIOPS_S3_FILE=/run/secrets/aiops/s3.json
.build/kube-aiops-db archive /data/portal.db
.build/kube-aiops-db fetch SHA256_FROM_ARCHIVE /restore/rehearsal.db
.build/kube-aiops-db status /restore/rehearsal.db
```

临时目录应可写且受保护，预留明文和密文两份快照空间。在 scratch 容器内使用工具时挂载专用临时卷并设置 TMPDIR。单对象密文上限 5,000,000,000 字节。对象名由快照摘要确定，拒绝覆盖。独立保存返回的 sha256 和对应密钥版本。恢复先验证密文认证、明文摘要和数据库完整性，只写入不存在的新文件。恢复后的首次启动隔离所有外发并核对队列。此快照不包含外置文件、密钥或远端通知数据库，需分别备份。

### V3.2 原型一致性修复

- 故障事件、RCA 选择列表、关联拓扑选择列表调用故障列表 API 的 `page` / `limit` 模式（1 起始，默认前端 10 条，最多 100 条）。返回实际授权匹配总数，旧游标调用兼容。过滤、跳页和详情回跳保留资源范围；告警中心只对已获取条目分页，不宣称全量告警数。
- 系统管理 → 投递与签收统一读取真实通知队列记录。已受理并不代表人员签收或故障恢复；签收操作仍使用原事件签收接口及审计。
- 资源管理 → 工具接入、存储与迁移；AI 服务 → 运维 Agent、CLI 命令、企微机器人；系统管理 → 通知渠道、平台健康；运维知识库 → 文档导入、Wiki 同步，复用已有接口、表单与执行入口。配置清单仅向管理员展示计数及后端类型，不返回凭据、地址、收件人或绑定明细，也不代表连通性已验证。
- 现阶段不能在浏览器中修改外部 Secret、进行主数据库迁移或归档恢复；厂商 MCP 实际联通、企微群聊 @、WebSocket 推送、主数据多实例一致性及生产外发需另行验收。
- 建议先升级 API，再发布 Web。新版列表使用 `origin` 与 `counts`，新版权限菜单依赖 `/api/v1/admin/status` 的新增能力字段。旧 API 缺少字段时，受限账号的部分入口会隐藏，旧版本还可能忽略建单来源过滤。
- 本次无表结构迁移。页码查询使用 SQLite 的 JSON 函数和聚合 FILTER。升级后核对同命名空间不同业务线的可见总数、分页回跳、同步只读账号与管理员操作。


## API 接口文档

默认在当前平台同源地址 `https://kube-aiops.example.com/apidox` 提供交互式 OpenAPI 参考，支持搜索、筛选、请求/响应定义、权限索引、cURL 复制与契约下载。无需额外部署 Swagger 容器或访问 CDN。升级时同时应用新版 API Deployment、镜像和 [API HTTPRoute](../deploy/api/httproute.yaml)，保留部署环境实际的域名、Gateway 引用及其他配置。

| 地址 | 用途 |
|---|---|
| `/apidox` | 文档页面（也接受末尾 /） |
| `/apidox/openapi.yaml` | 原始 OpenAPI 3.1 YAML |
| `/apidox/openapi.json` | 等价 JSON |
| `/apidox/catalog.json` | 静态权限目录补充接口索引 |

在 `deploy/api/deployment.yaml` 中 API 容器的 `env` 已显式定义：

```yaml
env:
  - name: API_DOCS_ENABLED
    value: "true"
```

改为 `value: "false"` 后滚动更新即可关闭页面、契约、权限目录和资源。未配置或空值默认 true；无效值阻止 API 启动。通过 GitOps 管理时同步修改声明式配置。手动验证示例（部署前替换实际域名）：

```bash
kubectl -n kube-aiops-system set env deployment/kube-aiops-api API_DOCS_ENABLED=false
kubectl -n kube-aiops-system rollout status deployment/kube-aiops-api
curl -sS -o /dev/null -w '%{http_code}\n' https://kube-aiops.example.com/apidox
curl -sS -o /dev/null -w '%{http_code}\n' https://kube-aiops.example.com/apidox/openapi.json
```

滚动更新完成后以上文档路径均应返回 404。恢复启用：

```bash
kubectl -n kube-aiops-system set env deployment/kube-aiops-api API_DOCS_ENABLED=true
kubectl -n kube-aiops-system rollout status deployment/kube-aiops-api
```

启停不修改现有业务接口认证、权限或 Kubernetes RBAC，不影响健康检查。启用后，使用与 Web 控制台同源的 HTTPS 地址并保留会话 Cookie。普通角色需在系统管理 → 权限管理授予平台全局权限 `system.apidox.read`。完成首登改密的管理员沿用平台权限。无有效会话时访问页面会跳转 Web 登录页，直接请求契约、目录、脚本或样式返回 401。已登录但未获授权返回 403。未配置平台身份服务的开发实例不提供匿名文档。升级时请同步更新前后端，清除代理上的旧缓存。文档不收集真实凭据或发起业务请求。当前契约包含部分历史接口，未完整建模的接口以权限索引标记，实际运行可用性和鉴权以服务端实现为准。健康检查与指标路径不在外部 HTTPRoute 中；可经内部 API Service 访问。
