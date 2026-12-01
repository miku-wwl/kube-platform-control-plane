# KPCP 工程续验与收尾

**最新候选的最终验收为 GO，Core Freeze 为 GO。** 已核验原构建输入和镜像身份。最近的验收 Guard 批次为 20261202-031554-51ce0e3e。

本次验收使用本地 `main` 工作树。起始 Git HEAD 为
`71ce17e9d4b29e4d1679ab3a965a29cac7f862f8`。Controller、Runner、固定 Git
夹具、独立 Kubernetes API 和 Terraform 状态均按批次绑定身份。该 SHA 为实验起点。发布提交中的构建输入以冻结清单复核，验收批次、镜像和
收据由发布证明追溯。[发布说明](release.md) · [机器证据](KPCP-continuation-evidence.json)

## 当前候选续跑

实时读取原检查点的 14 个 Workspace State，核对 lineage、serial 和 SHA-256。原 Plan、审批、Apply、Job、后端快照和不可变终态已经验明身份。原业务 Apply 没有重放。

两个停放的 Kind 节点恢复原 API UID。已按原镜像恢复两个失效的只读探针，并重新通过 Guard 私网 TLS 和模拟账号检查。固定 AWS Provider 5.100.0 通过锁文件校验后从节点内存只读缓存链接，实测探针工作区分配 0 KiB。试提交确认挂载只应用到指定命名空间内匹配的 Runner Pod。

Windows 工作区已安装的 AWS Provider 5.100.0 与硬链接镜像字节一致，两个包散列均匹配原锁文件。独立存储优化记录的三份 6.73.0 副本原时间戳未完整留档。

上一批真实通过五项审批上下文、五项扩展终态身份和三项上传中断场景。Guard 曾在许可证遥测缺失时安全停止，D 盘与 VHDX 增长均为 0。已登记 27 份 State 及原 Kubernetes 身份，实读证明确认原业务 Apply 仍唯一，最新 NoChange Plan 沿用同一执行上下文。

已到达验收边界的组包括 A_ContextDrift、B_TerminalIdentity、B_PartialUpload、B_SnapshotDrift、E04_AmbiguousApply、E05_PartialApply、E_ForeignJob、E_GitOutage、E_WrongAccount、F01_PartialDestroyApply、F02_F03_MissingDestroyTerminal、F_ApplySucceededBeforeConvergence、F_DestroyFinalizer、InfrastructureUpdate、RecoveryClosure。

当前候选已实际恢复 F01、F02/F03、E04、E05。四条故障链都使用新观察、新 Recovery Plan 和独立审批。F02/F03 的 Recovery Plan 为 NoChange。精确执行、并发审批拒重、Leader 接管、Runner 所有权以及业务 finalizer 收尾的具体回执已收录在机器证据。

续跑 Guard 样本中的 D 盘最低可用 61.80 GiB，VHDX 最大增长 0.000 GiB，累计 D 盘消耗峰值 0.000 GiB。

当前候选的 Controller 镜像已通过四项实际启动拒绝。十一项正式静态检查全部通过，包括 Go race、vet、构建、Console 测试与构建、Terraform 格式和 638 个本地 Markdown 链接。

跨批次独立观测的磁盘累计峰值为 0.048 GiB，原累计预算为 15 GiB。

Core Freeze 已由正式收尾批次 20261201-181743-06dfde24 封存。归档并核验 486 份 Artifact 和 36 份 State，随后按保存的 Terraform 计划销毁两个引导桶，两台专用 Kind 节点随正常清理移除。

## Pre-2.6 最终验收

**修复前构建 PASS。** `core-single` 真实执行从 Plan、精确审批和 Saved Plan Apply 到
NoChange、实际基础设施更新和独立 Destroy。更新测试使用同一 Stack、Workspace、
Runner 身份和新的 Class 版本，先验证旧桶仍存在，再执行新的独立审批。
旧 bucket 被替换，新 bucket 随正常 Destroy 清理。该批次复用了在停止信号
前完成、且 Controller/Runner OCI 和工作树指纹相同的 10 项不可变证据基线和
双目标隔离实证。

- 固定 Terraform 1.14.0 和 AWS Provider 5.100.0。隔离的 Windows CLI 使用已验证的
  文件系统镜像，Runner 使用 OCI 内嵌 Provider 镜像与只读 lockfile。实际本地
  Terraform 初始化、原生 S3 lock、占用时拒绝、工作区隔离和锁释放后重新 Plan 已复验。
  原生锁夹具的桶由保留的 Terraform 状态正常销毁。
- Core3 两个 kube-system UID、两条私网 TLS 路径和独立凭据已验证。真实 Controller
  Deployment 的双副本在 Plan、审批、Apply 和跨目标竞争中接管。工作区状态、业务
  环境和运行资源逐目标检查。A–F 的完整测量见本报告及机器证据。
- 业务 Pod 通过 IPv4-only Kind 网络工作。节点转发链只放行本轮 Pod 子网、已准入
  的两个 Kubernetes API 及外部 LocalStack 本地地址和端口。真实 Pod 访问
  `192.0.2.1:443` 返回拒绝并增加拦截计数。Scoped relay 的未授权作用域请求返回
  403。主机 Terraform 使用环回端点、固定凭据和拒绝代理。

## Phase 2.6 恢复验收

**修复前构建 PASS。** 当时的 Controller 与 Runner 镜像下，独立批次 `recovery-single` 的
四条故障保护和四条恢复路径均通过。批准前均未执行恢复变更，其中 F02/F03
通过新的 `NoChange` Plan 和独立审批完成正常收尾。

| 场景 | 独立 Recovery Plan UID | Recovery Apply UID | 收尾 |
| --- | --- | --- | --- |
| F01 部分 Destroy | `271d7f15-97ca-4017-a17f-b11fd71159fd` | `cc6022a9-d6db-4278-888f-4bb7b52fe8f9` | ChangesPresent，2 只 bucket 不存在，finalizer 正常释放 |
| F02/F03 Destroy 后终态丢失 | `0e4ddb94-9992-41df-8af5-b90e35962665` | `38263ec6-5c9b-487f-951e-53c15ce10e51` | NoChange，独立审批后正常释放 finalizer |
| E04 Apply 后终态丢失 | `75ef26a4-5e86-4c60-a572-8cb663ee542f` | `524e3fa8-11d1-4b81-a79b-89c29ea70f78` | ChangesPresent，1 只 bucket 由 Terraform 销毁 |
| E05 部分 Apply | `c6bf6eb0-54db-46b5-8bde-045bbf5f7341` | `0e9ecc4d-7463-471e-997d-2f5f635f3649` | ChangesPresent，2 只 bucket 均不存在，finalizer 正常释放 |

同一批次拒绝篡改报告、backend State serial 漂移、错误执行上下文和过期审批。
并发提交两份独立审批时，实际仅生成一个获准的恢复 Apply。每个恢复场景在审批
前进行真实双副本 Leader 接管。F01 收尾后 F02 Runner ServiceAccount UID 仍为
`5361daed-607a-4d90-8255-e6152f5bd935`，验证了隔离修复。

删除竞态的原 Go 批次保留 `FAIL`。测试在业务正常完成、Kubernetes 回收 Run 后
尝试读取该 Run 并收到 `NotFound`。后续 Guard 批次核对了重建的 Apply 闭包、
独立审批、实际 Job UID、Saved Plan 和 S3 终态摘要。Destroy Apply
`3240b189-5a74-4ba1-ac81-03c516d45bee` 返回成功，Workspace 保留 lineage 并收敛
至 serial 3，受管资源为零，业务资源、Environment 和 InfraStack 均查无。
新版测试验证先前观察到的 Run/Job UID 与持久化终态，再核对普通 finalizer 结果。

恢复限于受审 S3 bucket 删除。先检查原 Job、冻结的 Plan、Source、Backend、
Workspace 与执行身份，确认原变更静止。独立请求生成新的观测和只读报告，报告记录
State lineage、serial、摘要与实际 bucket 存在性。第二份审批绑定该 Recovery Plan
的 UID、摘要和上下文。Runner 在变更前重新观测状态，产出绑定新 Job 与原不确定
Run 的终态证据。只有匹配的终态和目标资源清单才能释放业务 finalizer。

Recovery3 的四个故障保护均触发。F01 实际以新的 `ChangesPresent` Plan
`89a2fedd-2185-4980-9fba-debbf98381d4` 和精确批准的 Apply
`9feb1676-8cf2-4537-a8a4-77ebfc5f3b41` 完成恢复，两只 bucket 通过 Terraform
正常销毁。报告篡改和同 lineage 的 serial 变化都在变更前被拒绝。同一批次还
用 Kubernetes admission 临时冻结测试 Stack 的 `LastConverged`，观测到 Apply
`b0b4e37a-80ca-4b25-bd0f-164060750513` 成功后才发出删除，恢复原闭包并执行
独立批准的 Destroy `07ec4d3f-9898-4473-b31c-1305fde4f8af` 完成收尾。

Recovery3 中，F01 正常结束时 Kubernetes 回收它持有的共享 `runner`。三个仍在
删除中的环境保留原 State 和业务 finalizer，后续 Recovery Plan Job 因
`serviceaccount "runner" not found` 未能创建 Pod。实现改为按 Environment UID
生成物理 ServiceAccount、Role、RoleBinding，校验三者的 controller owner 和权限。
新环境同 namespace、同名 Class Runner 配置也使用不同身份。升级兼容保留旧 Stack
已锁定的 Runner 名称和角色，要求已有身份的归属和权限可验证。

## Core Freeze 与独立审查

**修复前构建 GO。** A–F 通过了同一组 OCI 的真实联合回归。本轮重新验证了六种旧审批上下文
失效、五种真实终态篡改、三种上传中断、Source/Backend 快照漂移、错误账号、
Git 传输中断、外来 Job、持久意图与 Job Create 的时序及正常 Destroy 接管。
当前批次的收敛竞态测试也通过，重建所用 Apply
`53bfad1d-3122-4393-a341-1e9405a3b19c`，关闭用
`f8f557e3-1028-4557-b856-46c75787836a`。

Core 生命周期本身返回 PASS。后续 PowerShell 启动探针因测试 EXE 路径的作用域
报错。修复后，`core-single-finish` 在 Guard 下使用相同测试二进制补齐四项真实
启动拒绝和 11 项静态检查，完成当前专用集群与 Lease 的正常关闭。Core Freeze
同时核验原 Guard 完整准入、两个批次的相同镜像、原 EXE 哈希、正式启动记录和
清理收据。

单独的静态和目标启动批次 `static-4` 在 Guard 内完成。Go 项目包的单测、race、
vet 和生产构建均通过。Console 7 个测试、TypeScript 校验和 Vite 构建通过。
Terraform 两个配置目录的格式与 Markdown、Git diff 检查也通过，共 11 项。
固定 Controller 镜像的四个真实 Pod 分别拒绝错误 kube-system UID、未知 context、
错误 endpoint 和未知字段。Kubernetes Job UID 集合保持一致，启动探针 namespace
按正常生命周期删除。

| 审查发现 | 分类 | 处置和实证 |
| --- | --- | --- |
| 共享 Runner 由首个 Environment 的 ownerRef 回收 | 产品缺陷 | 环境 UID 隔离和旧身份校验已实现。新增聚焦 Go 回归及跨 F01/F02 的真实 Runner UID 连续性断言。 |
| JobRef 记录早于 Kubernetes Job 提交 | 正确性窗口 | 测试分别记录持久意图和实际 Job UID，断言接管后同一 run/job 保持身份，禁止以一次空读判定失败或重放。 |
| Apply 成功与 LastConverged 写入之间的删除 | 正确性窗口 | 只读重建依赖受信 Plan、Job、已核对终态和目标身份。Recovery3 已完成实测，后续批次的结果单独计入。 |
| Gate B 五项终态注入发生在真正的 Controller 停止前 | 测试缺陷 | 五项此前保存的状态摘要均匹配原始终态。修复驱动以暂停真实 Deployment 并等待所属 Pod 退出，注入前检查原终态尚未入账。 |
| Gate E 错误账号与外来 Job 的测试接线 | 测试缺陷 | 使用真实 Deployment Pod 日志，复用已预载的固定镜像和有限期限 Job。旧批次的 echo Job 镜像缺失，记录其从未启动，再以 UID 和 RV 条件暂停。 |
| Core3 的停止信号未被长测试及时消费 | 验收驱动缺陷 | Guard 记录外部许可证单次探测失败并发出 STOP。驱动新增子场景和审批前检查。阶段只有确认无活动作业、Runner Pod 和所属 Controller 副本后才能确认安全停止。 |
| S3 Recovery 对其他 Provider 和未知资源的处理 | 范围限制 | 不在受审 inventory 的资源保持 `RecoveryRequired`。需要带证据的新 Provider 合同才可扩展。 |
| 生产身份和跨故障域 | 后续生产要求 | 当前验收只在模拟账户和同一物理宿主机进行。生产工作负载身份规则、跨主机 HA、真实 AWS/EKS 和多 CNI 安全单独验收。 |

### 字段所有权修复后的首次 Core 回归

旧构建源码指纹为 `ddd7c07e9c918aa7a22459909df609466be20f82f06cc5a782b8dff61940cc2f`。
修复后候选构建为 `ed8dd4779302f6115954004556efa3aceb5620f4f1728ff18c4c60664a2c7a74`。
新 Controller manifest 为 `sha256:5223fc0342fb2735bf396d06f589652fa308463d72e34b5568314166417914c9`，
新 Runner manifest 为 `sha256:0fec4de40e010cf29527172195bdd687684ff58191608456bd3ec2226a623852`。
`core-fieldfix-live` 使用两套独立目标和该组新 OCI，从头执行 A–F，未启用旧证明复用。

| 上轮安全停止时的实测 | 当时结论 |
| --- | --- |
| 原生 S3 锁、STS、immutable artifact、跨工作区并发与正常销毁 | PASS |
| 平台 API 草稿和模板，精确审批，十条不可变证据检查 | PASS |
| 实际双 Controller 接管、NoChange、双目标隔离、基础 E 失败关闭 | PASS |
| 扩展审批上下文六项 | source PASS，其余五项尚未运行 |
| 扩展终态、上传和快照负例，Phase 2.6 完整恢复复验，基础设施更新及独立 Destroy | 安全停止前未到达 |
| 新镜像四项启动拒绝、正式静态矩阵和正常资源销毁 | 等待新 Guard 准入 |

修复后的轻量 Go Runtime 测试、Go 测试驱动编译、PowerShell 解析与 Git diff 检查已分别核对。
首次安全停止时，正式静态矩阵仍待后续 Guard 批次完成。
`TestLifecycle` 主测试在协作停止时为 SKIP。Go 进程返回 0，
Guard 的批次结论是 `COOPERATIVE_STOP`。

## Phase 3 Halter 组合

### 最新候选复验

原应用 `cfa634a1-ef84-4906-a951-ad6982bf8da8` 在只读批次 `20261201-184243-8a9dd502` 中恢复 6 个 Ready Pod、16,384 个槽位和 12 个测试键。六组原 PVC/PV 仍绑定至 2 GiB，实际 `/data` 为 2,028,392 KiB。原 Apply `e397ad1c-cdb3-4995-9917-992b2a70e7c8` 和 State serial 2、lineage、SHA-256 均已复核。

一次正式准入时 Windows 可用 4.63 GiB，低于该拓扑的 6.5 GiB 准入线。WSL 可用 8.29 GiB，D 盘可用 61.79 GiB。只读复验后按同一 Docker ID 停放了五个节点并保留所有卷。

Windows 内存回升后，Guard 批次 `20261201-221441-f6086d7b` 准入恢复了原五节点。两套 API UID、原应用 UID 和卷绑定都延续原夹具。目标私网 IP 变化后使用原 CA 重新验证 TLS，候选 Stage 以原 Secret UID 和 resourceVersion 更新了挂载端点，原注册表摘要保持一致。

批次 `20261201-221538-ef2c036f` 的验收驱动把 Kind 的单清单 OCI 索引当作候选清单，因而在镜像观察处超时。已按实际 OCI 索引验证其唯一清单的摘要，并在恢复后的两个 Controller Pod 上核对运行时身份。原业务 Apply 保持唯一。旧 Plan 的不可变终态已重新验证，新增读操作为相同执行上下文的 NoChange Plan。

独立应用 `bc0c2cc5-7c9d-4686-b02e-d5644d5ca74d` 经真实 Halter 槽位迁移达到当前代就绪。验收驱动改用 ResourceSet 登记的目标命名空间和 UID，沿用原候选 Runner 的 Apply 和 workspace，随后再验证同名键隔离。

实际分片收缩已将槽位迁回三个分片。Halter 在下一个五分钟轮询发布第 5 代就绪，早先的六分钟验收窗口先到期。续跑沿用原应用与扩容证据，并在当前代重读原数据。

首轮资源滚动实测峰值为 2 个不可用 Pod，超出门槛。Halter 兼容补丁改用实际角色判断，在替换当前主 Pod 前先做计划内主从切换。续跑核对原有复制、分片、故障和隔离回执，并以原限值重测受影响的滚动与配置步骤。

最新正式 Guard 批次 `20261202-031554-51ce0e3e` 通过双集群完整准入。准入时 Windows 7.75 GiB，WSL 8.30 GiB。

原业务测试的实测主体在 `20261201-231930-e7c0e416` 全部走完。末尾的测试回调晚于上下文释放，原测试返回 FAIL。保持原收据，修正回调，并在 Guard 下针对同一已收尾夹具单独验证，随后正常归档。

原应用在候选 Controller 下实际完成 3→4→3 分片与每分片 1→2→1 副本，每次变化后均读回 12 个键并核对当前 Generation 的 `KPCPReady`。主 Pod 被删除后已替换。暂停一个原测试 Worker 时，另一 Worker 上的副本实际晋升，离线期间和回归后均读回 12 个键。以 350 毫秒间隔观测资源滚动，峰值为 1 个不可用 Pod，Valkey 运行配置漂移由 Halter 收敛。

独立应用使用候选 Runner，通过同名键数据隔离和正常 Destroy。原应用先解除 Kubernetes 生命周期阻塞，随后才开始 Terraform Destroy。注入 Destroy 终态缺失后使用新观察和独立审批完成恢复。CSI 按身份回收原应用 6 个卷、扩缩容后保留的 7 个卷和独立应用 3 个卷。

已从归档复核 `NoChange` Recovery Plan `235c235f-4058-431b-b124-80e0d017c9f6`、独立审批 `cc3695d3-2ba8-43f3-b29a-3f6e04b526b6` 和保存计划的 Apply `16d162a4-b123-4ad8-9820-930bfd61585f`。实际 Job 的不可变终态为 `Succeeded`，终态 State 保持原 lineage、serial 3，受管资源为空。

引导桶清理首次在生成 Plan 前发现旧 Windows Provider 缓存缺少可执行文件。以原锁文件核验同版本私有副本后，使用原 Terraform State 和已经散列的归档继续执行。

收尾归档重新验明 81 份 Artifact 和 3 份终态 State，原 Terraform 所属的两个引导桶按保存的 Destroy Plan 销毁。测试 Provider 内存镜像已解除挂载，两套专用 Kind 集群和五个节点已正常移除。

正式批次跨 Lease 共同计入原 20 GiB 预算，D 盘与 VHDX 计入峰值 0.105 GiB。

收尾后 C 盘可用 70.86 GiB，D 盘 61.76 GiB，活动 VHDX 82.61 GiB，Windows 可用内存 13.04 GiB，WSL 11.12 GiB。

最终释放本轮私有 Go 构建缓存及 Terraform Provider 副本，C 盘可用字节实测增加 4.13 GiB。

独立审查重新散列 76 项封存构建输入，随后核对字段所有权、Runner 归属、审批和不可变终态、恢复接管、数据面、测试卷和外部模拟端点证据。Kind Worker 故障和 Rawfile 数据验证的故障域为单物理宿主机。

### 修复前的运行记录

**PARTIAL。** 下列实测属于 Core 已通过的修复前构建。分片变更阻止了这套构建完成
当时的后续数据面验收。

管理与应用目标分别使用 `0dae7832-ca98-45ee-9331-2d7d46188257` 和
`6c8fb1fa-0140-4777-8757-54cad2bc76d1`，目标由一个控制平面与三个独立 Kind
Worker 组成。实际安装的 Halter 镜像摘要为
`sha256:4495eb37e7d5a90269ec139c9490e01bd920e4ac31707af4d9368d3ef201009a`，
补丁摘要为 `fb58a772427e0d084d6e7407fe8b45e3e37fbde1c8c6794417bcb7145adb11a2`。
所有业务测量沿用同一目标、Controller、Runner、Halter 及 Valkey 构建。

- **Terraform 与应用边界**。原计划 `d87e8f8c-0eb7-4329-80f9-32ee9a3f31e5` 经
  独立审批 `af33b7f5-8d83-4361-99de-dbf516fbe4f9` 后执行 Apply
  `e397ad1c-cdb3-4995-9917-992b2a70e7c8`，实际 Job
  `620651a3-dd5f-4aab-8c15-387db381f6c5`。目标应用在审批前不存在。
  续跑重新核对 Source Bundle、不可变终态、工作区 `cache` 的 lineage
  `3d0df7c3-fb72-97fa-ad2f-be8272553bc7` 与 serial 2。
- **真实就绪与数据**。相同应用 UID `cfa634a1-ef84-4906-a951-ad6982bf8da8`
  的首代就绪传至 `PlatformEnvironment`。3 分片、每片 1 副本、6 Pods，
  16,384 slots 均在线，12 次实际写入逐项读回。
- **挂载文件系统在线扩容**。在同一 Pod UID
  `0477cfd0-af26-40f7-a5ee-245de6576bd3` 上写入受限的 545 MiB 测试文件，
  触发实际使用率超过 50% 的 Halter 扩容策略。6 个 PVC 均从 1 GiB 扩到
  2 GiB，同一个 `/data` 挂载从 996,780 KiB 扩至 2,028,392 KiB，
  12 个 Valkey 数据键再次读回，随后删除负载文件。
- **续验记录**。首次 Guard bootstrap 的客户端镜像标签解析被拒绝代理拦截。
  CSI 与 Valkey 改用固定平台 manifest。后续在业务启动前按 6.5 GiB 门槛安全停机，
  回收一次 WSL 干净文件缓存后使用原集群重新准入。上游指标容器缺失导致首次
  应用超时。固定 sidecar 后，续验驱动发现 Apply 使用 `RetainedBundle`，
  从其对应 Plan 校验 Git revision 并核对保存的源码包。每次失败的原日志、
  Guard receipt、业务 UID 和状态证据均可追溯。

- **双应用隔离和回收**。第二个应用的 Terraform Apply 有单独的 Plan、Approval、
  Job 和 ResourceSet。补齐三个准确 Worker 的 `/dev/loop8` 到 `/dev/loop31`
  路径后，三个已绑定卷经 CSI 挂载，应用达到 3 分片及 16,384 slots。两个应用读写
  同名键时各自得到独立值。第二个应用先正常删除，再由 Terraform 按独立审批
  执行 Destroy。三个原 UID 的卷先验证 Retain，再按 UID 进行限定测试卷清理。
  原应用的扩容 Pod 和 12 个键在续跑中再次核对。
- **阻塞发现和产品修复**。将原应用从 3 调到 4 分片时，真实 API 拒绝
  `.spec.shards`。相同名称的字段管理器同时存在 Create 产生的 Update 条目
  与 SSA Apply 条目，旧条目继续持有该字段。ResourceSet 将冲突传播为
  `RuntimeApplyFailed`，业务保持未就绪，Terraform 已完成的基础设施保持原状。
  修复使用 Kubernetes 客户端的 `csaupgrade`，对资源版本和实际 UID 核验后
  迁移本管理器的创建字段，后续 Apply 保持非强制。真实 API 回归先复现旧冲突，
  再证明原资源 UID 上的更新成功，并验证外部管理器的字段仍会冲突。
  [Kubernetes 字段管理](https://kubernetes.io/docs/reference/using-api/server-side-apply/#field-management)
- **当时待实测**。分片和副本完整扩缩、Primary/Pod/Worker 故障恢复、滚动健康与
  配置漂移均需补跑。原应用在 Terraform 不确定删除恢复中的完整联动、原应用
  保留卷和新构建的完整生命周期也仍待完成。

KPCP 负责环境、Terraform、审批、目标身份、ResourceSet 所有权和业务就绪传播。
Halter 负责 Valkey 的成员、slots、复制、故障转移、存储和配置。合成验收入口要求
同一 Controller/Runner OCI 的 Core Freeze 已完成，再选择上游
`v0.0.50`、源版本 `015921f26abe77fdb95ee78e5ea1bd452283f51f` 和 Valkey
`9.1.3`。兼容性构建保留受审补丁与上游发布镜像身份。KPCPReady 核对当前
Generation 与真正的复制及拓扑。

在线扩容测试使用固定 OpenEBS Rawfile v0.15.3 的 Retain StorageClass。
测试写入有上限的文件跨过 Halter 阈值，在**同一 Pod UID 的 `/data` 挂载文件
系统**观察容量增长，并复读实际写入的 Valkey keys。另有 shard/replica 扩缩、
Primary Pod 退出、原 Docker Worker 掉线及恢复、滚动健康、配置漂移与跨环境隔离
断言。历史上看到的 6 Pods、6 PVC/PV 和 16,384 slots 作为此前健康记录保留。
[OpenEBS 真实扩容机制](https://openebs.io/docs/main/user-guides/local-storage-user-guide/local-pv-rawfile/advanced-operations/rawfile-resize)

## 资源所有权与清理

| 批次 | 核对结果 |
| --- | --- |
| Phase 2.5 原始 F04 | 命名空间 `kpcp-1793611893090112000` 和四条历史链按原收据保留。原始 MiniStack 执行环境独立于本轮 LocalStack。 |
| 前一轮中断和数据遗失 | 最新基础设施交接清点十个历史 Kind 集群、126 个历史 CR、六个历史 Controller 处于隔离，六只历史 Artifact Bucket 缺失。当前读取可核对 Docker 节点身份和停止状态。 |
| Recovery1 / Recovery2 | 两次 bootstrap 分别发现 Git 多架构 manifest 导入和缺少 HTTP server。两批均在临时实验范围内终止，核销 Lease 后清理所属 Kind。 |
| Recovery3 | F01 正常清理。三条旧 Runner 背景依赖的环境保留原 finalizer、State 和 Artifact，其两台实验节点已按原身份停放。 |
| Core1 / Core2 / Core3 | Core1 的 native lock 正常退出，Go EXE 参数解析在创建生命周期夹具前失败。Core2 缺少显式预期集群 UID，重新准入拒绝。Core3 原生锁通过。因故障驱动和停止信号问题保留的业务夹具已有 State 摘要、资源身份和停止记录。 |
| `recovery-single` 及独立清理 | 归档并核对 133 份 Artifact 和 5 份 State。用原 bootstrap State 和保存的 Destroy Plan 正常销毁 2 只 bootstrap bucket，移除 namespace 与专用管理集群。原闲置目标节点也按核对身份正常移除。 |
| `core-single` 及续验 | 当前 Core 业务资源、namespace、bootstrap bucket 和两个本轮专用 Kind 节点已正常清理。原失败的启动探针包装器记录与后续 PASS 都保留。 |
| Phase 3 | 原应用和独立应用均完成普通 finalizer 与 Terraform 销毁。16 个专属测试卷由 CSI 回收。归档核验 81 份 Artifact 和 3 份终态 State 后，销毁两个引导桶并移除五个专属 Kind 节点。 |
| Core 字段修复后首次停放 | 候选命名空间 `kpcp-1796073554918430900` 包含 30 个已登记的 CR、3 个本轮所属桶及 14 个工作区 State。State 的 lineage、serial 和 SHA256 已只读归档，两个专属 Kind 节点当时按原 Docker ID 停放，随后恢复并完成正常清理。 |

### 资源门禁与继续条件

候选 Core 于 10:18 通过完整准入，当时 D 盘可用 60.68 GiB。Guard 在 10:33
观察到 15 GiB 消耗并发出 STOP，VHDX 增长约 14 GiB，D 盘可用降至约
45.87 GiB。驱动已确认两个集群的作业静止并将 Controller 停为 0，Guard
正常释放租约。外部模拟器在停止样本仍处于许可证激活与持久化状态。

上轮安全停止后曾把四份可重建的 Windows Provider 缓存保留到 C 盘私有目录，约回收 2.65 GiB。
当时 D 盘的续验私有文件合计约 2.35 GiB。即使移走这些文件，磁盘可用空间
仍低于 60 GiB 的准入线。活动 Docker VHDX 非稀疏，保留其持久数据和外部
LocalStack 当前运行状态。2026-12-01 14:09 NZDT 再次执行正式
`HostPreflight`，D 盘可用 45.71 GiB，距门槛 14.29 GiB。磁盘是当次准入的
唯一拒绝项。独立存储优化后，本轮已重新进行正式主机和完整准入。

最终只读快照核对 10 个历史 Kind、13 个原节点 Docker ID 与全部停放状态。
LocalStack 容器 ID、启动时刻和重启计数与任务起始快照一致，健康为 `healthy`，
重启计数为 0。业务试验均使用本地模拟账号，真实 AWS 和 EKS 未参与。

外部 LocalStack 的容器 ID、启动时刻、重启计数、运行许可和持久化只读核对。实验
使用当前模拟账户和专属 State/Artifact 命名。历史 Bucket 缺失单独记录为原事故中
的数据损失，资源处置继续封存。机器证据保留各所存 State 的 lineage、serial、
摘要及可核验资源名。原始 kubeconfig、令牌、私钥及未脱敏日志留在私有目录。
[机器证据](KPCP-continuation-evidence.json)

## 最终状态矩阵

矩阵针对当前工作树候选构建。修复前四条 Recovery 的 PASS 和当时 Core Freeze GO 由前文对应的镜像与证据单独证明。

```text
PRE_2_6                        = PASS
PHASE_2_6                      = PASS
PHASE_3                        = PASS
INFRASTRUCTURE_GUARD           = VERIFIED
RESOURCE_BUDGET_ADHERENCE      = VERIFIED
LOCALSTACK_EXTERNAL            = VERIFIED
TERRAFORM_ONLY                 = VERIFIED
EXACT_APPROVAL                 = PASS
IMMUTABLE_EVIDENCE             = PASS
MULTI_TARGET_ISOLATION         = PASS
RECOVERY_E04                   = PASS
RECOVERY_E05                   = PASS
RECOVERY_F01                   = PASS
RECOVERY_F02_F03               = PASS
RECOVERY_SAFETY                = PASS
RECOVERY_MECHANISM             = PASS
HISTORICAL_F04_RECOVERY        = RETAINED
HISTORICAL_ENVIRONMENT         = ISOLATED
CORE_CONTROL_PLANE_FREEZE      = GO
HALTER_COMPOSITION             = PASS
STATEFUL_APPLICATION           = PASS
STATEFUL_DATA_PLANE            = PASS
STATEFUL_FAILOVER              = PASS
STATEFUL_STORAGE               = PASS
SECURITY_REGRESSION            = PASS
NEW_FIXTURE_CLEANUP            = PASS
HISTORICAL_RESOURCE_LEDGER     = VERIFIED
REAL_AWS_USED                  = FALSE
REAL_EKS_DEPLOYED              = FALSE
FINAL_ENGINEERING_ACCEPTANCE   = GO
```
