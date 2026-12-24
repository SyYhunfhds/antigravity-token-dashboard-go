# AGENTS.md — 工程规范与编码约束

本项目为 **Antigravity 额度与用量看板**（GoFrame v2 + React 单文件跨平台版）。所有贡献者与 AI Agent 在本仓库内编写、重构、评审代码及提交 Git Commit 时，必须严格遵守以下规范。

## 技术栈约定

- **后端框架**：GoFrame v2（`glog` 文件轮转日志、`gdb` ORM + `github.com/gogf/gf/contrib/drivers/sqlite/v2`、`gf gen dao`、`gf gen ctrl`、`gf build`）。
- **依赖注入**：`github.com/samber/do/v2`，每个可注入模块提供 `New<Name>WithInjector(i do.Injector) (<Type>, error)` 及 `var Package = do.Package(...)`。
- **配置管理**：`github.com/creasty/defaults` + GoFrame `gcfg` YAML（支持零配置启动；不使用环境变量配置）。
- **前端工程**：React + TypeScript + Vite + Tailwind CSS + `pnpm`，构建产物通过 `//go:embed` 内嵌进单文件可执行程序。
- **跨平台构建**：`CGO_ENABLED=0` 交叉编译 Windows / Linux / macOS 六平台（Windows 启用 `-H=windowsgui` 与 `fyne.io/systray` 托盘，macOS 本机 `CGO_ENABLED=1` 可启用原生 Cocoa 状态栏托盘）。

---

## 核心编码与工程规则（强制）

### 1. 禁止魔法字面量与不连续整型枚举
- 禁止任何形式的魔法字面量（数字、字符串、状态码、策略标识等）。
- 所有字面量必须提取为单文件内或包级别的枚举值，且**必须使用新类型**（`type Xxx ...`），禁止使用类型别名（`type Xxx = ...`）或无类型常量。
- 禁止依赖魔法字面量做策略分支判断；禁止无意义的“换壳”魔法字面量。
- 后端整型枚举值**必须连续**（例如 `ReasonNone = 1; ReasonCompleted = 2; ReasonFailed = 3` 允许；禁止 `StatusNone = 100; StatusRunning = 200` 等跳跃式不连续整型枚举）。

### 2. 禁止浅封装与跨层渗透
- `controller/` 负责参数校验、编排调度 `repo` 以及对 `repo` 报错进行脱敏处理。
- `repo` 层必须对上层 DTO 无感知，禁止依赖控制器请求/响应结构体。
- 禁止 `controller` 对 `service` 做无意义的简单透传浅封装。

### 3. 泛型与类型约束优先
- 无论后端还是前端，抽象优先级严格为：**带类型并集约束的泛型 > `[T any]` 泛型 > `interface`**。
- 禁止使用无 `satisfied` 约束的空 `interface` 或 `map[string]any`。
- 禁止使用 `any`（或 TypeScript `any`），除非下游必须执行 JSON 序列化并跨进程传递。

### 4. 变量声明与调用代码块边界
- 禁止连续编写多个 `:=` 短变量声明，必须使用 `var ( ... )` 显式约束声明代码块边界。
- 多个无副作用（无 `err` 或其他必须停下来处理的返回值）的函数调用，必须使用 `{ ... }` 代码块显式包裹以清晰界定执行边界。

### 5. 简洁命名与链式风格
- 标识符命名最多使用两个简单单词（例如状态机跃迁用 `To` 优于 `Transfer`）。
- 除非找不到合适近义词，禁止使用高于 CET-4 词汇难度的单词。
- 接口设计上，**链式 API 优于嵌套 API**。

### 6. 小接口隔离
- 小接口必须对上层状态编排无感知。
- 禁止上下层级模块之间互相垂直侵入依赖。

### 7. 第三方库选型
- 允许并鼓励按需选用成熟第三方库，唯一硬性限制：**不得引入包含传染性/扩散性开源协议的依赖**（如 GPL、AGPL 等）。

### 8. Git Commit 前缀规范
仅允许使用以下四种提交前缀：
- `feat`：新增功能
- `fix`：修复 Bug
- `refactor`：架构迭代（改动范围大，且可能改变历史行为）
- `docs`：添加代码注释或增补文档

### 9. Git Commit 正文规范
每次提交的 Commit 正文必须包含以下三部分：
1. **本期改动新增功能或修复的 BUG**（简述）
2. **机制**（简述核心实现原理与数据流）
3. **相对于上一个提交的改动**（详述改动面、模块增删、历史行为变化等）

> 正文中不需要附带单元测试结果；若存在性能基准测试（Benchmark），可按需附入。

### 10. 测试用例提交规范
- 除非确有必要，且能够确保测试用例准确无误覆盖本次提交、作者愿意持续维护，否则**禁止提交任何测试用例**。
