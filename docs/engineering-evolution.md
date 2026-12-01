# KPCP 工程验收历史记录

2026-12-02 的最终验收为 GO。四条恢复、Core Freeze、Halter 数据面、资源门禁和最终清理的实测见续验报告。
[工程续验与收尾](KPCP-continuation-acceptance.md)

2026-11-30 NZDT。工作树基线为 `main` 的
`71ce17e9d4b29e4d1679ab3a965a29cac7f862f8`。工程修改留在本地。
**2026-11-30 的验收为 NO_GO。** 当时核心控制面仍待 Freeze。 两条新建 Apply 故障链
已在真实 Kind、Terraform 和外部 LocalStack 中正常恢复。Docker 引擎
随后失联，阻断完整回归、Valkey 数据面验收和剩余资源回收。
验收范围为 Linux 容器上的 Kind、外部 LocalStack、固定 Terraform S3
模块和经审查的 Halter 版本。历史 MiniStack、Minikube 和四条 F04 链
继续使用原证据。 [历史 Freeze](phase2.5/qa/PHASE25_FINAL_FREEZE.md)

## Pre-2.6 环境迁移

Docker Desktop 的 Linux engine 与 Kind v1.36.4 节点建立了独立的管理和
目标 API。Windows 通过 `127.0.0.1:4566`、Runner Pod 通过
`host.docker.internal:4566` 访问既有 LocalStack。独立的 kubeconfig、
CA、kube-system UID 和目标发现绑定保留了 API 身份检查。运行时使用
固定的 Controller、Git init 和 Runner OCI 引用，部署不依赖管理
Controller 辨认容器引擎。

Terraform bootstrap 用固定 provider 构建独立的 State 和 Artifact
桶，并在正常回收后销毁。State 使用 S3 原生锁与按工作区分离的键。
原生 Terraform 测试验证被占用的锁阻止原工作区 Plan，独立工作区仍可
Plan，释放后原工作区恢复。另验 STS 账户、IAM 只读 ListRoles、S3
条件写入、同内容重试、冲突写入、篡改和明确 404。CLI 和 SDK 使用的
虚拟账户为 `000000000000`。故障前只读检查记录了同一个外部容器
`localstack-main`，服务报告版本 `2026.11.1`、`edition=pro`，当时 Docker
记录为零次重启。本轮未发出任何 LocalStack 生命周期或配置操作。引擎失联后
无法复核容器现状。
[开发](development.md) · [部署](deployment.md) · [环境收据](engineering-evidence.json)

首个全链路在 D 读取 Job 时遇到持久化执行意图和 Create RPC 之间的短
窗口。随后确认两个真实 Job 完成。复验只允许没有记录 Job UID 时继续
等待，完整保留所有权、并发和重启断言。另一轮发现 Terraform 即使有
本地 provider 镜像源也会查询并列的公网 registry。固定 AWS provider
从默认直连安装路径排除。断网 Docker 容器内以只读 lockfile 完成
Terraform init，运行时不依赖 registry 查询。

## Phase 2.6 恢复架构

F04 的根因落在 Job 与基础设施状态之间。旧 Controller 在终态丢失或
部分变更后保留 finalizer，缺少把旧的不确定性转换为新观测、Plan 和
显式审批的流程。

现在恢复请求绑定旧 Run UID，要求可证实的终态 Job UID、冻结的 source
bundle、backend、workspace、执行身份和目标。ResourceSet 正常清理后，
恢复 Plan 以 Terraform refresh 和 S3 只读存在性检查获取新证据。原 Plan
报告中的 lineage、serial、digest 和已批准资源范围是观测锚点。若云端
资源存在而状态里没有它，恢复保持关闭。

每个新 Recovery Plan 有独立 UID，`ChangeApproval` 绑定二进制 Plan、
观测报告和执行上下文。Runner 在保存的 Plan 执行前重新比对状态及云端
观测，并由 Terraform 在 backend 锁下检查保存计划的新旧。执行后还要
证明领域资源和 Terraform 范围均已清空，才可以标记完成。已经执行完的
Destroy 仍走独立的 NoChange Recovery Plan 审批。最终状态与确切的
InfraStack spec 绑定，覆盖删除时 Kubernetes 可能增加 generation 的情况。
[恢复操作](deployment.md#recovery-of-an-uncertain-deletion)

支持范围为使用直接 emulator 身份、可完整枚举的受审模块所管理的 S3 bucket
删除闭环。独立审查补上了后台存储保护与观测身份约束。Runner 拒绝把
Artifact 或 backend 桶纳入恢复范围，并拒绝以委托角色执行观测范围无法证明
相同的恢复。旧 Job 不可验证、旧 Plan 无状态观测、任意 provider、
云端孤儿及继续业务收敛的请求都保持关闭。原始历史 Kubernetes API 返回连接拒绝，
四条历史链和状态保留在原环境。

## Phase 3 Halter 编排

管理集群只在基础设施和目标证明成立后发布真实 `ValkeyCluster`。
Halter 管理 StatefulSet、分片槽位、副本、故障转移、配置和存储。KPCP
保留应用 CR 的 UID 和 ResourceSet 所有权，按波次记录资源创建意图，
在正常删除时等待 CR 清理后再发 Terraform Destroy Plan。每个 Environment
使用以 UID 派生的 namespace，保留策略检查目标 StorageClass。
[上游对照](halter-gap-analysis.md) · [架构](architecture.md)

上游 `Available` 缺少可用的 generation 合约。本地兼容补丁要求上游本轮
健康检查、槽位、拓扑与滚动更新均完成，再发布当代 `KPCPReady`。首次
实部署发现 upstream 的可选 resource requirements 在 StatefulSet 路径
被直接解引用，已修复 nil 处理。后续 PostStart 实验确认 Windows 的 Git
archive 将嵌入脚本逐行转成 CRLF，Linux hook 实际失败。安装脚本以
`core.autocrlf=false` 导出固定 Git 对象。实部署的第三版 Operator manager
manifest digest 为 `sha256:9e41de387e208e6ba560d8ffd8f4358cbfa4a3f011732d1351fea37e9ec27140`，
已核对新 ConfigMap 中 Linux hook 的 CRLF 数为零。这些部署作为隔离兼容性
实验记录，正式 Phase 3 验收仍受前置 Freeze 门禁约束。独立目标配置了三台 Kind
worker，故障域仍在同一物理主机。首次测试在 Generation 1 得到真实
`KPCPReady=False` 并超时。修复后重试在宿主盘空间不足时中止，数据面验收尚缺。

## 独立工程审查

- 审批保持 exact saved-plan，删除后的无变化恢复也走独立审批。变更前
  的可靠失败和实际可能发生 mutation 的失败按证据分类。
- Terraform Runner 在 Kubernetes Job 的创建状态落盘后执行。读到已知
  Job UID 却无法找到 Job 仍会失败关闭。
- 应用读取按目标和当前 UID 验证。应用创建不会为已存在的未知资源补写
  所有权，状态 journal 保留部分创建的可观察证据。UID 和 resourceVersion
  同时约束 prune。
- 首批多目标实验中，`concurrent-infra` 的 Apply 已有可信终态，但删除请求先于
  写入 `LastConverged`。加入只读重建路径，重新校验原 Plan、Runner 结果、
  backend 和目标后才能继续计划。旧夹具上的实环境回归受 Docker 故障阻断。
- 测试证书具备管理权限。以 PlatformEnvironment 为应用与基础设施的生命周期入口，
  生产级 RBAC、NetworkPolicy、跨物理主机故障域、Valkey 密码轮换仍待验收。
  Kind local-path 提供 Retain 语义。真实扩容需要具备 CSI controller/node 扩容的
  独立存储，验收需测量 Pod 内文件系统，并校验扩容前后的实际数据。
  [CSI 扩容契约](https://kubernetes-csi.github.io/docs/volume-expansion.html)
- 固定 S3 lab 模块的 bucket 名来自管理员设置。部署必须为每个环境分配
  唯一基础设施输入及不同 backend/workspace 组合。用多个 Class 指向同一
  S3 资源或跨 namespace 重复相同工作区的行为不在受验范围。对持续修改
  和管理权交接还需要长期、跨控制面的测试。

## 实验结果

**LIVE VERIFIED** 使用本轮新环境的运行证据。各门禁保留子用例的结果。
生产源码与实验镜像有不同的时间点，机器收据分别记录当前变更集哈希以及每次
实际运行所用的 OCI digest。
[验收收据](engineering-evidence.json)

| 门禁 | 结论 | 本轮现场证据 |
| --- | --- | --- |
| 环境迁移底座 | LIVE VERIFIED | Docker Desktop Linux engine 29.9.3，Kind 0.33.0，节点 Kubernetes 1.36.4。Host、Kind Node、Runner Pod 到外部 LocalStack 的路由均实际使用。Terraform CLI 锁竞争与工作区隔离、STS、S3 不可变写和 IAM 只读成功。 |
| A / B | LIVE VERIFIED（首批） | A 的精确审批和 B 的 Plan、Source、Backend 篡改与证据缺失检查通过。使用最终离线 Runner 的 B 复验中途遇到 Kubernetes API 失联。 |
| C | LIVE VERIFIED（首批） | 两副本 Deployment 在 Active Plan 和 Pending Approval 期间分别退出 Leader Pod，记录同一 Lease UID 与新持有者。原 Run 连续性与 NoChange 子测试通过。 |
| D | PARTIAL | 两个独立目标的 Apply Job 实际完成。首批测试读取 JobRef 与 Job Create 的短窗口而提前失败。等待条件修正后，完整 D 门禁未能重跑到终态。 |
| E | PARTIAL | E04 Apply 已成功但终态丢失与 E05 部分 Apply 的保护通过。之后两条链完成 fresh Plan、独立审批、重启接管、exact Apply 和正常 finalizer。完整 E 组合故障回归尚缺。 |
| F | PARTIAL | F01 证实实际删除一个桶、另一个桶仍在，只有一次 Destroy Apply。F02/F03 证实原 Destroy 成功但终态对象写入被拒绝，重启后保持围栏和 finalizer。两个 Destroy 场景的 F04 恢复未到终态。 |
| Recovery 负例 | MOCK VERIFIED / NOT RUN | 单测覆盖不同 lineage、回退或同 serial 内容变化、不支持资源、云端孤儿、读探测被拒绝、backend 桶混入和观测身份不一致。恢复特有的审批过期、凭据变化和状态在审批后漂移尚缺全链路复验。 |
| Halter 编排 | PARTIAL | KPCP 通过真实 saved-plan Apply 后在独立目标创建 `cache.halter.io/v1alpha1` CR，KPCP 等待当代 Ready。Halter 镜像和 CRD/RBAC 已实部署。独立数据面验收受阻。 |
| Valkey 数据与存储 | BLOCKED | 现有验收程序包含 12 键写读、分片与副本扩缩、主 Pod 故障、滚动采样、配置漂移、PVC/PV 保留、应用先清理。上述检查未完成实测。节点级故障、第二应用环境、与平台不确定执行恢复组合及真实在线扩容也未验收。 |

### 故障注入与恢复收据

| 场景 | 恢复 Plan UID | 恢复 Apply UID | 最后结果 |
| --- | --- | --- | --- |
| E04 已执行 Apply，终态丢失 | `57af0602-cbb2-4c3a-8114-7c39c2e9b42e` | `9dd56bfc-ccc6-4814-9aef-4f9fb79bd86d` | 同一 lineage，重新观测后 serial 2→3。重复审批请求只执行一次恢复 Apply，1 个桶明确不存在。 |
| E05 部分 Apply | `f528569b-8735-43a1-b095-67e4592002c1` | `92fe719c-10f7-49a3-a2f6-78c88ae0deb4` | 正常释放 Environment 和 Stack finalizer，预期范围的 2 个桶明确不存在。 |
| F01 部分 Destroy | — | — | 原 Job `44ac4646-e043-4f63-92f3-8f8d42c577ee` 确认真实部分变更，恢复仍待完成。 |
| F02/F03 已执行 Destroy，终态丢失 | — | — | 原 Destroy 保护通过，需补充独立 NoChange 恢复审批和资源收尾证据。 |

保留的失败批次包含不受支持的 Git transport、旧 Runner registry 查询超时、
JobRef 的测试时序窗口、上游资源配置空值、CRLF hook 和工作站空间事件。
约 12:52 NZDT，Kind API 相继返回连接重置或拒绝，外部 LocalStack 端口也失联。
把本轮约 4.3 GB 的可重建 Terraform provider 文件移到 D 盘后，C 盘有约
4.4 GB 可用。Docker Desktop 状态仍显示 running，但两条 Docker API 命名管道
均返回 500，Kind 和 LocalStack 仍不可达。Docker 引擎内部故障原因未能确认。
已把 Terraform 子进程的临时空间定位到私有夹具目录，成功销毁后释放夹具
provider 缓存。 [故障批次与端点探测](engineering-evidence.json)

### Ownership 与清理台账

- S3 合约与 native lock 夹具的桶已由 Terraform 销毁。第一次锁测试失败保留了
  诊断，其 bootstrap 桶在独立清理中由 Terraform 销毁。
- 首批 Recovery 环境 `kpcp-1795993881458603100` 的 namespace 和 bootstrap
  桶已按正常流程清理。所属 Kind 节点最终删除未能通过 API 核实。
- R2 的两条 Apply 故障链已正常收尾。R2/F01–F03 相关夹具、R3/F01 剩余桶、
  baseline、首轮 Halter 和只到 bootstrap init 的 Halter 重试，以及其专属
  Kind 节点的收尾仍待核。台账保留各夹具 namespace、bootstrap 状态目录、
  状态中的桶身份和最后观测的检查点。本轮的 Git fixture 服务和故障 relay
  已停止，Scope 与故障收据留存。 [本轮资源台账](engineering-evidence.json)
- 历史 namespace `kpcp-1793611893090112000` 和四条 F04 链保留原证据。
  未迁移状态，未强制移除 finalizer，未重写旧实验成绩。 [历史资源收据](phase2.5/qa/evidence/final-acceptance-20261102/retained-resources.public.json)

### 静态与本机回归

当前源代码通过 `go test ./... -count=1`、`go test -race ./... -count=1`、
`go vet ./...`、`go build ./...`。Console 的 7 个测试、TypeScript 检查和 Vite
构建通过。Terraform 格式与 bootstrap 配置校验通过。7 个 CRD 和 DeepCopy 与
controller-gen v0.16.5 的重新生成一致。Kubernetes 和 LocalStack 的 opt-in 测试
按上表单独计入。本地工作树保留本轮修改。

### 最终状态矩阵

| 项目 | 状态 | 验收依据 |
| --- | --- | --- |
| PRE_2_6 | **PARTIAL** | 环境连通、S3/STS/IAM、锁与 exact Apply 已实测。最终版本的完整更新、多目标和删除链仍待复验。 |
| PHASE_2_6 | **PARTIAL** | 两条真实恢复闭环，另外两条仅完成故障保护。 |
| PHASE_3 | **BLOCKED** | 已实际部署 Operator 和 CR，前置 Freeze 未过，数据面实验受宿主故障阻断。 |
| LOCALSTACK_EXTERNAL | **VERIFIED** | 复用了事先存在的外部实例，并记录启动身份和只读探测。结束时无法再次取 Docker 容器状态。 |
| TERRAFORM_ONLY | **VERIFIED** | 已观察的所有本轮 AWS 模拟基础设施创建和销毁都来自 Terraform。SDK/CLI 用于读探测、Artifact 和受控数据面。 |
| RECOVERY_MECHANISM | **PARTIAL** | E04/E05 真正恢复，F01/F02 恢复执行与最终清理受阻。 |
| HISTORICAL_F04_RECOVERY | **RETAINED** | 原 Kubernetes API 不可达，历史资源、状态和证据保留。 |
| CORE_CONTROL_PLANE_FREEZE | **NO_GO** | D、E、F 强制回归及当前镜像一体化复验未齐。 |
| HALTER_COMPOSITION | **PARTIAL** | 真 Operator 与跨目标 CR 创建已观察，应用 Ready 验收待完成。 |
| STATEFUL_APPLICATION | **BLOCKED** | 数据读写、故障恢复、数据保留和在线扩容均缺最终活体验收。 |
| SECURITY_REGRESSION | **NOT_VERIFIED** | A/B/C 与关键安全负例已测，修复后的完整矩阵和恢复专属负例仍未验收。 |
| RESOURCE_CLEANUP | **PARTIAL** | 若干桶和 namespace 已正常销毁，最后几批资源需恢复 API 后逐项比对 UID 和状态。 |
| REAL_AWS_USED | **FALSE** | 模拟账户、显式 endpoint、受控 fixture 路由。 |
| REAL_EKS_DEPLOYED | **FALSE** | 仅使用 Kind 执行。 |
| FINAL_ENGINEERING_ACCEPTANCE | **NO_GO** | 审批、恢复、状态应用和清理中仍有强制验收项未闭环。 |

恢复验收需要 Docker Linux API、专属 Kind API 和现有 LocalStack 重新可访问。
先核对原 namespace、Run/Job UID、留存状态及云端清单，再从原夹具完成 F04
恢复和普通清理。完整 A–F 通过后，才可把新的 Halter 应用测试计入 Phase 3
正式验收。 [复验入口](development.md#test-matrix) · [恢复和清理](deployment.md)
