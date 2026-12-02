/// <reference types="vite/client" />
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useState,
  type Context,
  type ReactNode,
} from 'react'

export type Language = 'en' | 'zh'

const chinese: Record<string, string> = {
  Fixture: '夹具',
  'Run UID': '运行 UID',
  'Execution binding and saved Plan': '执行绑定与 Saved Plan',
  'AI-assisted draft': 'AI 辅助草稿',
  Approval: '审批',
  Architecture: '架构',
  Dashboard: '仪表盘',
  'Halter Valkey': 'Halter Valkey',
  Name: '名称',
  Search: '搜索',
  Settings: '设置',
  Terraform: 'Terraform',
  Theme: '主题',
  Warnings: '警告',
  'Use this class': '使用此环境类',
  '1–10 nodes, up to ten environments and two concurrent plans.':
    '1–10 个节点，至多 10 个环境和 2 个并发 Plan。',
  '1–3 nodes, up to three environments and one concurrent plan.':
    '1–3 个节点，至多 3 个环境和 1 个并发 Plan。',
  'A Ready EnvironmentClass is required.':
    '需要一个已就绪的 EnvironmentClass。',
  'AI draft': 'AI 草稿',
  'API connection': 'API 连接',
  'API status': 'API 状态',
  'API unavailable': 'API 不可用',
  'AWS provider': 'AWS 提供程序',
  Account: '账户',
  'Active Terraform runs': '活跃 Terraform 运行',
  'Adjust the appearance and layout to suit your preferences.':
    '调整外观与布局偏好。',
  'Advisory provider': '建议生成服务',
  After: '变更后',
  'Allowed regions': '可选区域',
  'Allowed regions (comma-separated)': '允许区域（逗号分隔）',
  'Allowed regions must be unique and non-empty.':
    '可选区域必须非空且不能重复。',
  Appearance: '外观',
  Applications: '应用',
  Apply: '执行',
  'Apply execution finished': 'Apply 执行结束',
  'Apply execution started': 'Apply 开始执行',
  'Apply run created': 'Apply 运行已创建',
  'Approval gate': '审批关口',
  'Approval policy': '审批策略',
  'Approval policy must be Manual or Automatic.':
    '审批策略必须为 Manual 或 Automatic。',
  'Approval record submitted': '已提交审批记录',
  'Approval recorded': '审批已记录',
  'Approval records the exact Plan binding for controller reconciliation.':
    '审批记录绑定到此确切 Plan，由控制器继续协调。',
  Approvals: '审批',
  'Approve exact plan': '批准此确切 Plan',
  Approved: '已批准',
  'Artifact preview': '制品预览',
  'Artifact storage is not configured for the local console.':
    '本地控制台尚未配置制品存储。',
  Asc: '升序',
  Automatic: '自动审批',
  'Awaiting approval': '等待审批',
  'Back to Home': '回到首页',
  Backend: '状态后端',
  'Backend and runner': '后端与执行器',
  'Backend and runner service accounts must match.':
    '后端与 Runner 必须使用相同的服务账户。',
  'Backend configuration must exist in each environment namespace. Ready confirms class admission and controller reconciliation; source access, runner images and infrastructure execution are checked later.':
    '每个环境命名空间中都必须存在后端配置。Ready 仅确认类别准入及控制器协调完成；来源访问、Runner 镜像和基础设施执行会在后续阶段检查。',
  'Backend configuration name': '后端配置名称',
  Before: '变更前',
  'Before and after': '变更前后',
  Blocked: '已阻止',
  Build: '构建',
  Cancel: '取消',
  Capacity: '容量',
  'Capacity and approval': '容量与审批',
  'Capacity limits cannot be negative.': '容量限制不能为负数。',
  'Change node count only. The control plane plans and reconciles the resulting generation.':
    '这里仅调整节点数。控制平面会为新代次生成计划并继续协调。',
  'ChangeApproval created': '审批记录已创建',
  'Changes present': '存在变更',
  ChangesPresent: '存在变更',
  'Choose a Ready class and an existing namespace.':
    '请选择已就绪的环境类和已有命名空间。',
  'Choose a page from the Console navigation.': '请从控制台导航中选择页面。',
  'Choose a region allowed by the class.': '请选择环境类允许的区域。',
  'Choose a template': '选择模板',
  'Choose between default expanded, compact icon-only, or full layout mode':
    '可以选择展开、紧凑或全宽布局',
  'Choose between inset, floating, or standard sidebar layout':
    '可以选择内嵌、浮动或标准布局',
  'Choose between left-to-right or right-to-left site direction':
    '可以选择从左到右或从右到左',
  'Choose between system preference, light mode, or dark mode':
    '可以选择系统偏好、浅色或深色模式',
  'Choose how the Console looks on this device.':
    '设置控制台在此设备上的外观。',
  Class: '环境类',
  'Class Templates': '环境类模板',
  'Class YAML': '环境类 YAML',
  'Class configuration': '环境类配置',
  'Class constraints': '环境类约束',
  'Class created': '环境类已创建',
  'Class deletion requested': '已请求删除环境类',
  'Class identity': '环境类标识',
  'Class name': '类别名称',
  'Class runtime profile': '环境类运行配置',
  'Class template saved': '环境类模板已保存',
  'Class templates': '环境类模板',
  'Class version': '环境类版本',
  Classes: '环境类',
  'Cleanup evidence': '清理证据',
  Clear: '未阻止',
  'Clear filters': '清除筛选',
  Close: '关闭',
  'Cluster ARN': '集群 ARN',
  'Cluster ID': '集群标识',
  'Command palette': '命令面板',
  Compact: '紧凑',
  'Complete the required fields to preview YAML.':
    '填写必填字段后可预览 YAML。',
  'Concurrent applies': '并发 Apply',
  'Concurrent plans': '并发 Plan',
  'Configuration validation passed': '配置校验通过',
  'Configure a class-based environment for the control plane to reconcile.':
    '根据环境类配置环境，由控制平面协调。',
  'Confirm deletion': '确认删除',
  'Confirm the reviewed binding. The controller determines whether the matching saved Plan can proceed.':
    '确认已审核的绑定。控制器会判断匹配的 Saved Plan 能否继续执行。',
  'Connection profile reference': '连接配置引用',
  Console: '控制台',
  'Console could not render': '控制台无法渲染',
  'Console information': '控制台信息',
  'Controller image': '控制器镜像',
  Converged: '已收敛',
  'Convergence evidence': '收敛证据',
  'Copy as new version': '复制为新版本',
  'Create a separate class from {{name}}. Existing environments keep their current reference.':
    '以 {{name}} 为基础创建独立环境类。现有环境继续使用原引用。',
  'Create an environment from an EnvironmentClass to get started.':
    '通过 EnvironmentClass 创建第一个环境。',
  'Create class': '创建类别',
  'Create environment': '创建环境',
  Created: '创建时间',
  'Current appearance': '当前外观',
  'Current conditions': '当前条件',
  'Current environment counts by phase.': '按阶段统计当前环境数。',
  DELETE: '删除',
  Dark: '深色',
  'Data retention policy': '数据保留策略',
  Default: '默认',
  'Default region': '默认区域',
  'Default region must be included in allowed regions.':
    '可选区域必须包含默认区域。',
  Delete: '删除',
  'Delete class': '删除环境类',
  'Delete environment': '删除环境',
  'Delete template': '删除模板',
  'Delete this saved class configuration.': '删除这份已保存的环境类配置。',
  Deleting: '删除中',
  'Deletion requested': '已请求删除',
  Denied: '已拒绝',
  'Derived from the immutable Terraform plan; informational only.':
    '来自不可变 Terraform Plan，仅供查阅。',
  Desc: '降序',
  'Describe your environment': '描述所需环境',
  Description: '说明',
  'Desired capacity updated': '期望容量已更新',
  'Desired state': '期望状态',
  'Desired topology and reported readiness.': '期望拓扑和已报告的就绪情况。',
  Destroy: '销毁',
  Details: '详情',
  Direction: '文字方向',
  'Display language': '显示语言',
  'Displays the mobile sidebar.': '显示移动端侧边栏。',
  'Do not supply resolved credential identity in the class.':
    '类别不能直接提供已解析的凭据身份。',
  'Draft YAML': '草稿 YAML',
  'Effective plan input digest': '有效 Plan 输入摘要',
  'Emulator execution profile and module inputs (JSON)':
    '模拟器执行配置与模块输入（JSON）',
  'Enable Valkey': '启用 Valkey',
  Enabled: '已启用',
  'Enter a JSON array of resource definitions.': '请输入资源定义的 JSON 数组。',
  'Enter a class version.': '请输入版本号。',
  'Enter a positive whole number.': '请输入正整数。',
  'Enter a template title.': '请输入模板标题。',
  'Enter a whole number of nodes.': '请输入整数节点数。',
  'Enter a whole number within the supported range.':
    '请输入有效范围内的整数。',
  'Enter an object containing executionProfile and/or string-valued inputs.':
    '请输入包含 executionProfile 或字符串值 inputs 的对象。',
  'Enter at least one shard.': '请至少设置一个分片。',
  'Enter zero or more replicas per shard.': '请输入每分片零个或更多副本。',
  Environment: '环境',
  'Environment Builder': '环境构建器',
  'Environment Classes': '环境类',
  'Environment class': '环境类',
  'Environment classes': '环境类别管理',
  'Environment configuration': '环境配置',
  'Environment detail sections': '环境详情分区',
  'Environment generation': '环境代次',
  'Environment health': '环境健康',
  'Environment identity': '环境标识',
  'Environment limit': '环境数量上限',
  'Environment name': '环境名称',
  'Environment owner UID': '所属环境 UID',
  'Environment phase': '环境阶段',
  'Environment submitted': '环境已提交',
  Environments: '环境',
  'Environments requiring approval': '需要审批的环境',
  'Environments using class': '使用该环境类的环境',
  Evidence: '证据',
  Execution: '执行配置',
  'Execution context digest': '执行上下文摘要',
  'Execution role ARN': '基础设施执行角色 ARN',
  'Execution timeout': '执行超时',
  'Executor and runner image / Terraform version must match.':
    '执行器与 Runner 的镜像和 Terraform 版本必须一致。',
  'Executor working directory': '执行工作目录',
  'Existing environments must release this class before deletion.':
    '删除前须解除现有环境对该环境类的引用。',
  'Existing finalizers continue cleanup. Any Terraform Destroy plan requires a separate approval.':
    '现有 finalizer 会继续清理。Terraform Destroy Plan 需要单独审批。',
  Expires: '过期时间',
  Failed: '失败',
  False: '否',
  'Filter classes…': '筛选环境类…',
  'Filter environments…': '筛选环境…',
  'Finalizer cleanup': 'Finalizer 清理',
  'Find a Console page or change theme.': '查找控制台页面或切换主题。',
  Finished: '完成时间',
  'Fix these configuration errors': '请修正以下配置问题',
  'Fixture data': '测试夹具数据',
  Floating: '浮动',
  Font: '字体',
  'From the latest readiness condition': '来自最新就绪条件',
  'Full layout': '全宽布局',
  'Generate an advisory draft, then review and submit the manual form separately.':
    '生成建议草稿后，请审核内容并单独提交手动表单。',
  'Generate draft': '生成草稿',
  'Generating…': '生成中…',
  Generation: '代次',
  'Generation {{count}}': '代次 {{count}}',
  'Go Back': '返回',
  'Go to first page': '转到第一页',
  'Go to last page': '转到最后一页',
  'Go to next page': '下一页',
  'Go to page {{number}}': '转到第 {{number}} 页',
  'Go to previous page': '上一页',
  'Halter image': 'Halter 镜像',
  Healthy: '健康',
  Hide: '隐藏',
  Identity: '基本信息',
  'In the current inventory': '当前清单中的环境',
  Incarnation: '实例标识',
  Indeterminate: '结果不确定',
  InfraStack: '基础设施栈',
  'InfraStack created': '基础设施栈已创建',
  Infrastructure: '基础设施',
  Inset: '内嵌',
  'Inventoried resources': '清单内资源',
  Inventory: '清单',
  'Inventory limit exceeded': '已超出清单上限',
  JobFailed: 'Job 失败',
  'Keep the description within 1000 bytes.': '说明最多 1000 字节。',
  'Keep the title within 120 bytes.': '标题最多 120 字节。',
  'Kubernetes admission rejected this class configuration.':
    'Kubernetes 准入校验拒绝了此类别配置，请查看技术详情。',
  Label: '标签',
  Language: '语言',
  'Last applied run': '最近已执行的运行',
  'Latest Terraform evidence': '最近的 Terraform 证据',
  'Latest plan': '最新 Plan',
  'Latest transitions in the environment inventory.':
    '环境清单中的最近状态变更。',
  Layout: '布局',
  'Left to Right': '从左到右',
  'Lifecycle timeline': '生命周期时间线',
  Light: '浅色',
  'Linked original run UID': '关联原始运行 UID',
  'Loading…': '加载中…',
  'Lock timeout': '锁等待超时',
  'Manage platform environments and review their reconciliation state.':
    '管理平台环境并查看协调状态。',
  'Manage your console preferences and review the release configuration.':
    '管理控制台偏好并查看发布配置。',
  'Management role ARN': '管理角色 ARN',
  Manual: '人工审批',
  'Manual configuration': '手动配置',
  'Maximum nodes': '最大节点数',
  'Minimum node count cannot exceed maximum.':
    '最少节点数量不能大于最多节点数量。',
  'Minimum nodes': '最小节点数',
  Namespace: '命名空间',
  'Network policy profile': '网络策略配置',
  'New classes become available after controller reconciliation.':
    '新环境类在控制器协调后可用。',
  'New environment': '新建环境',
  No: '否',
  'No Terraform runs yet': '尚无 Terraform 运行记录',
  'No approval records': '暂无审批记录',
  'No change': '无变更',
  'No conditions have been recorded yet.': '尚无条件记录。',
  'No current Plan': '暂无当前 Plan',
  'No environment classes yet': '尚无环境类别',
  'No environments': '暂无环境',
  'No infrastructure record': '暂无基础设施记录',
  'No lifecycle evidence yet': '尚无生命周期证据',
  'No matching results.': '没有匹配的结果。',
  'No recent activity': '暂无最近活动',
  'No recovery-linked runs': '暂无关联 Recovery 的运行',
  'No resource changes': '没有资源变更',
  'No results found.': '未找到结果。',
  'No run': '暂无运行记录',
  'No runtime record': '暂无运行时记录',
  'No saved templates': '暂无已保存的模板',
  NoChange: '无变更',
  'Node count': '节点数量',
  'Node count exceeds the class maximum.': '节点数超过环境类上限。',
  'Node count is below the class minimum.': '节点数小于环境类最小值。',
  Normal: '常规',
  'Not created': '尚未创建',
  'Not ready': '未就绪',
  'Not recorded': '未记录',
  'Not requested': '未请求',
  'Only the S3 backend is supported.': '后端类型仅支持 S3。',
  'Open environment': '打开环境',
  'Open row actions': '打开行操作',
  'Open theme settings': '打开主题设置',
  Operation: '操作',
  'Operator image': 'Operator 镜像',
  'Operator image digest': 'Operator 镜像摘要',
  'Operator manifest reference': 'Operator 清单引用',
  Outcome: '结果',
  Overview: '概览',
  'Overview navigation': '概览导航',
  'Page not found': '找不到页面',
  'Page {{current}} of {{total}}': '第 {{current}} 页，共 {{total}} 页',
  Pending: '等待中',
  'Pending approvals': '待审批环境',
  'Pinned source commit': '固定来源提交版本',
  Plan: '计划',
  'Plan approval recorded': 'Plan 审批已记录',
  'Plan dependencies': 'Plan 依赖',
  'Plan digest': 'Plan 摘要',
  'Plan execution finished': 'Plan 执行结束',
  'Plan execution started': 'Plan 开始执行',
  'Plan failed': 'Plan 失败',
  'Plan identity': 'Plan 标识',
  'Plan preview unavailable': 'Plan 预览不可用',
  'Plan report': 'Plan 报告',
  'Plan run UID': 'Plan 运行 UID',
  'Plan run created': 'Plan 运行已创建',
  'Plan topology': 'Plan 拓扑',
  PlanComplete: 'Plan 已完成',
  Planning: '生成 Plan 中',
  Platform: '平台',
  'Platform Control Plane': '平台控制平面',
  'PlatformEnvironment created': '平台环境已创建',
  Present: '应存在',
  Progressing: '进行中',
  Provider: '提供方',
  'Published Halter configuration': '已发布的 Halter 配置',
  'Read-only view of unsettled mutations and recovery evidence.':
    '只读查看未决变更与恢复证据。',
  'Readiness condition': '就绪条件',
  Ready: '就绪',
  'Ready environments': '就绪环境',
  'Ready replicas': '已就绪副本',
  'Recent activity': '最近活动',
  Reconciled: '已协调',
  Reconciling: '协调中',
  'Record approval': '记录审批',
  Recorded: '已记录',
  Recovery: '恢复',
  'Recovery required': '需要恢复',
  'References and digests from the latest run in this environment.':
    '此环境最近一次运行的引用与摘要。',
  Refresh: '刷新',
  Region: '区域',
  Release: '发布版本',
  'Release-pinned Runner, Terraform and Halter configuration.':
    '与正式发布版本绑定的 Runner、Terraform 和 Halter 配置。',
  'Reload the page and try again.': '重新加载页面后重试。',
  'Replace the example target UID and emulator settings with values from your deployment.':
    '将示例目标 UID 和模拟器配置替换为实际部署值。',
  'Replicas per shard': '每分片副本',
  'Report digest': '报告摘要',
  'Request a Halter-managed Valkey cluster at creation.':
    '在创建时请求由 Halter 管理的 Valkey 集群。',
  'Request failed': '请求失败',
  Requested: '已请求',
  Required: '待审批',
  Reset: '重置',
  'Reset all settings to default values': '将所有设置恢复为默认值',
  'Reset layout options to default': '恢复默认布局',
  'Reset sidebar style to default': '恢复默认侧边栏样式',
  'Reset text direction to default': '恢复默认文字方向',
  'Reset theme preference to default': '恢复默认主题',
  'Resource changes from the immutable Plan projection.':
    '来自不可变 Plan 投影的资源变更。',
  ResourceSet: '资源集合',
  'ResourceSet created': '资源集合已创建',
  Result: '结果',
  'Retention policy': '保留策略',
  Retry: '重试',
  'Review Plan': '审核 Plan',
  'Review and approve': '审核并审批',
  'Review the graph and resource changes from the latest immutable Plan.':
    '查看最新不可变 Plan 的拓扑和资源变更。',
  'Review the highlighted form fields.': '请检查标出的表单字段。',
  'Right to Left': '从右到左',
  'Rows per page': '每页行数',
  'Run identity': '运行标识',
  'Runner image': 'Runner 镜像',
  'Runner image digest': 'Runner 镜像摘要',
  'Runner service account': 'Runner 服务账户',
  Running: '运行中',
  Runtime: '运行时',
  'Runtime OS': '运行系统',
  'Runtime and advanced settings': '运行时与高级配置',
  'Runtime architecture': '运行架构',
  'Runtime mutation blocked': '运行时变更已阻止',
  'Runtime mutation fence': '运行时变更栅栏',
  'Runtime reconciliation': '运行时协调',
  'Runtime resources (JSON, optional)': '运行时资源（JSON，可选）',
  'Runtime role ARN': '运行时访问角色 ARN',
  'Save a template from a validated class configuration or existing class.':
    '从已校验的配置或现有环境类保存模板。',
  'Save as template': '保存为模板',
  'Save capacity': '保存容量',
  'Save class template': '保存环境类模板',
  'Save template': '保存模板',
  'Saved Plan': '已保存的 Plan',
  'Saved Plan reference': 'Saved Plan 引用',
  'Saved template': '项目模板',
  'Saved templates': '已保存的模板',
  'Select a Ready EnvironmentClass in Manual configuration first.':
    '请先在手动配置中选择已就绪的环境类。',
  'Select a class': '选择环境类',
  'Select a class to view its target and limits.':
    '选择环境类后查看目标和限制。',
  'Select a region': '选择区域',
  'Select an available EnvironmentClass.': '请选择可用的环境类。',
  'Select layout style': '选择布局样式',
  'Select sidebar style': '选择侧边栏样式',
  'Select site direction': '选择页面文字方向',
  'Select the console display language.': '选择控制台显示语言。',
  'Select theme preference': '选择主题偏好',
  'Select {{option}}': '选择{{option}}',
  'Set the font used by the Console.': '设置控制台使用的字体。',
  Shards: '分片',
  Sidebar: '侧边栏',
  'Skip to main content': '跳到主要内容',
  'Small development': '小型开发环境',
  'Source bundle digest': '源代码包摘要',
  'Source path must stay within the repository.':
    '来源路径必须是仓库内的相对路径。',
  'Source repository URL': '基础设施仓库地址',
  'Source revision': '源码修订',
  'Source, backend and Runner': '源码、后端与 Runner',
  'Spec digest': '规范摘要',
  'Start from a published class template.': '从已发布的环境类模板开始。',
  'Start from the release configuration or a saved EnvironmentClass template.':
    '使用发布版配置或已保存的环境类模板。',
  State: '状态',
  Status: '状态',
  'Storage and image settings from the referenced EnvironmentClass.':
    '引用环境类中的存储和镜像配置。',
  'Storage class': '存储类',
  'Storage size': '存储容量',
  'Store this configuration for reuse in new classes.':
    '保存此配置，供创建环境类时复用。',
  'Submitting…': '提交中…',
  Succeeded: '成功',
  System: '跟随系统',
  Target: '目标',
  'Target and execution': '目标与执行',
  'Target cluster': '目标集群',
  'Target configuration': '目标配置',
  'Target discovery digest': '目标发现摘要',
  'Target identity': '目标标识',
  'Target incarnation UID': '目标实例 UID',
  'Team development': '团队开发环境',
  'Technical details': '技术详情',
  'Template deleted': '模板已删除',
  'Template name': '模板名称',
  'Template or source class not found': '找不到模板或来源环境类',
  Templates: '模板',
  'Terminal result': '终端结果',
  'Terminal result digest': '终端结果摘要',
  'Terraform directory': 'Terraform 目录',
  'Terraform parallelism': 'Terraform 并行数量',
  'Terraform plan visualization is not available for this run.':
    '此运行没有可用的 Terraform Plan 可视化。',
  'Terraform run': 'Terraform 运行',
  'Terraform runs': 'Terraform 运行记录',
  'Terraform version': 'Terraform 版本',
  TerraformJobPending: '等待 Terraform Job',
  TerraformJobRunning: 'Terraform Job 运行中',
  'The API did not return valid JSON.': 'API 响应不是有效的 JSON。',
  'The API redacted this class. Copying and template creation are unavailable.':
    'API 已脱敏该环境类。无法复制或保存为模板。',
  'The API redacted this configuration. Choose a different source.':
    'API 已脱敏此配置。请选择其他来源。',
  'The API redacted this template. Copying is unavailable.':
    'API 已脱敏该模板。无法复制。',
  'The Console API exposes run references and evidence summaries. Job identity, state lineage and serial remain in controller evidence.':
    '控制台 API 提供运行引用和证据摘要。Job 标识、State lineage 和 serial 请查阅控制器证据。',
  'The Console can configure Valkey during environment creation. The Environment update API changes node count only. Cluster generation, Pods, PVCs and primary roles are outside this read model.':
    '创建环境时可配置 Valkey。环境更新接口仅支持节点数。此视图未包含集群代次、Pod、PVC 或主节点角色。',
  'The class environment limit has been reached.':
    '已达到环境类的环境数量上限。',
  'The emulator execution profile is invalid.':
    '模拟器执行配置无效，请查看技术详情。',
  'The environment changed while this page was open. Refresh the detail and try again.':
    '页面打开期间环境已发生变化。请刷新详情后重试。',
  'The graph does not match the current run identity.':
    '拓扑图与当前运行标识不匹配。',
  'The infrastructure is not waiting for this approval.':
    '基础设施当前未等待此审批。',
  'The resource identity changed. Reopen the dialog before retrying.':
    '资源标识已更改。请重新打开对话框后重试。',
  'The reviewed Plan changed. Open the latest Plan for a new review.':
    '已审核的 Plan 发生变化。请打开最新 Plan 重新审核。',
  'The saved Plan has expired or has no recorded expiration.':
    'Saved Plan 已过期或没有记录过期时间。',
  'The target identity or connection profile is invalid.':
    '目标身份或连接配置无效，请查看技术详情。',
  'Theme Settings': '主题设置',
  'This plan predates optional architecture evidence, or that evidence is unavailable.':
    '此 Plan 生成于架构证据功能之前，或该证据暂不可用。',
  'This run does not require approval.': '此运行无需审批。',
  'This run is no longer the current Plan for this environment.':
    '此运行已不是该环境的当前 Plan。',
  'This run is not associated with the current environment.':
    '当前环境未关联此运行。',
  Timeline: '时间线',
  'Timeline entries are reconstructed from current Kubernetes conditions and immutable run/approval timestamps; the CRDs do not retain every historical condition transition.':
    '时间线由当前 Kubernetes 条件和不可变运行及审批的时间戳重建。CRD 不保留所有历史条件变更。',
  Title: '标题',
  'Toggle Sidebar': '切换侧边栏',
  'Toggle columns': '切换显示列',
  'Toggle theme': '切换主题',
  'Total environments': '环境总数',
  True: '是',
  'Type a command or search...': '输入命令或搜索…',
  'Type {{name}} to confirm': '输入 {{name}} 以确认',
  Unavailable: '不可用',
  Unbounded: '无上限',
  Unknown: '未知',
  'Update capacity': '更新容量',
  'Update preferences': '更新偏好',
  Updated: '更新时间',
  'Use a Kubernetes namespace name.': '请使用有效的 Kubernetes 命名空间名称。',
  'Use a Kubernetes resource name.': '请使用有效的 Kubernetes 资源名称。',
  'Use credential references; inline credentials and Secret resources are not accepted.':
    '请使用凭据引用；不接受内嵌凭据或 Secret 资源。',
  'Use draft in form': '将草稿填入表单',
  'Use template': '使用模板',
  'Validate a versioned configuration before creating an EnvironmentClass.':
    '创建 EnvironmentClass 前先校验版本化配置。',
  'Validate configuration': '校验配置',
  'Validate the current form with the Platform API to review diagnostics and YAML.':
    '通过平台 API 校验当前表单并查看诊断信息和 YAML。',
  'Validating…': '校验中…',
  'Validation and YAML': '校验与 YAML',
  'Valkey image': 'Valkey 镜像',
  'Valkey was not requested': '未请求 Valkey',
  Version: '版本',
  'Versioned policies for targets, Terraform execution, capacity and stateful workloads.':
    '管理目标、Terraform 执行、容量和有状态工作负载的版本化策略。',
  View: '视图',
  'View run': '查看运行',
  'Waiting for Plan evidence': '等待 Plan 证据',
  'Waiting for complete Plan evidence.': '等待完整 Plan 证据。',
  'Waiting for controller': '等待控制器',
  Warning: '警告',
  YAML: 'YAML',
  'YAML appears after validation.': '校验后显示 YAML。',
  'YAML preview': 'YAML 预览',
  Yes: '是',
  clusterARN: '集群 ARN',
  clusterID: '集群标识',
  connectionProfileRef: '连接配置引用',
  create: '创建',
  delete: '删除',
  executionRoleARN: '基础设施执行角色 ARN',
  generation: '代次',
  incarnationID: '集群实例标识',
  networkPolicyProfile: '网络策略配置',
  'no-op': '无操作',
  nodes: '个节点',
  operatorImage: 'Operator 镜像',
  operatorImageDigest: 'Operator 镜像摘要',
  operatorManifestRef: 'Operator 清单引用',
  optional: '可选',
  pending: '等待中',
  replace: '替换',
  runtimeArchitecture: '运行架构',
  runtimeOS: '运行系统',
  runtimeRoleARN: '运行时访问角色 ARN',
  'source.revision must be a pinned 40-64 character hexadecimal commit.':
    'source.revision 必须固定为完整的 40–64 位十六进制提交哈希。',
  'target ': '目标：',
  update: '更新',
  valkeyImage: 'Valkey 镜像',
  '{{bytes}} / 4000 bytes': '{{bytes}} / 4000 字节',
  '{{count}} failed or indeterminate latest runs':
    '最新运行中有 {{count}} 项失败或结果不确定',
  '{{count}} selected': '已选 {{count}} 项',
  '{{field}} is required.': '{{field}} 为必填项。',
  '{{field}} must be a JSON object.': '{{field}} 必须是 JSON 对象。',
  '{{field}} must be a valid Kubernetes name.':
    '{{field}} 必须是有效的 Kubernetes 名称。',
  '{{field}} must be positive.': '{{field}} 必须大于零。',
  '{{field}} requires version, resource and object.':
    '{{field}} 必须包含 version、resource 和 object。',
  '{{option}} option preview': '{{option}} 选项预览',
}

type Translate = (
  key: string,
  values?: Record<string, string | number>
) => string
type LanguageContextValue = {
  language: Language
  setLanguage: (language: Language) => void
  t: Translate
}

// Reuse the context during Vite updates so mounted providers and hooks stay paired.
const LanguageContext: Context<LanguageContextValue | null> =
  import.meta.hot?.data.languageContext ??
  createContext<LanguageContextValue | null>(null)
if (import.meta.hot) import.meta.hot.data.languageContext = LanguageContext
const storageKey = 'platform-console-language'

function getInitialLanguage(): Language {
  try {
    const saved = window.localStorage.getItem(storageKey)
    if (saved === 'en' || saved === 'zh') return saved
  } catch {
    // Storage may be unavailable in restricted browser contexts.
  }
  return 'en'
}

export function LanguageProvider({ children }: { children: ReactNode }) {
  const [language, setLanguageValue] = useState<Language>(getInitialLanguage)
  const setLanguage = useCallback((next: Language) => {
    document.documentElement.lang = next === 'zh' ? 'zh-CN' : 'en'
    setLanguageValue(next)
  }, [])
  const t = useCallback<Translate>(
    (key, values) => {
      let message = language === 'zh' ? (chinese[key] ?? key) : key
      for (const [name, value] of Object.entries(values ?? {})) {
        message = message.replaceAll(`{{${name}}}`, String(value))
      }
      return message
    },
    [language]
  )

  useEffect(() => {
    try {
      window.localStorage.setItem(storageKey, language)
    } catch {
      // The selection still works for the current page when storage is unavailable.
    }
    document.documentElement.lang = language === 'zh' ? 'zh-CN' : 'en'
    document.title = language === 'zh' ? 'KPCP 平台控制平面' : 'KPCP Console'
  }, [language])

  return (
    <LanguageContext.Provider value={{ language, setLanguage, t }}>
      {children}
    </LanguageContext.Provider>
  )
}

// eslint-disable-next-line react-refresh/only-export-components
export function useI18n() {
  const context = useContext(LanguageContext)
  if (!context) throw new Error('useI18n must be used inside LanguageProvider')
  return context
}
