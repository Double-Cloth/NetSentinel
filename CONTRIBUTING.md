# 贡献指南

## 开始任务

阅读 [README](README.md)、[项目协作规范](AGENTS.md)和[详细项目计划书](Documentation/Planning/01_详细项目计划书.md)。从[文档目录](Documentation/README.md)查找相关设计与验收记录。界面改动同时遵循[设计规范](DESIGN.md)。

通过 Issue 记录需求、缺陷、开发或文档任务、需求变更。关联 UC/US、WP、规则或测试编号，填写负责人、验收标准及目标增量。任务一般拆分为 4—12 人时，依赖任务通过 Issue 关联。同一业务主题的相似需求优先合并为一个 Issue，在正文保留各用户故事和验收编号；避免为每条需求机械创建独立 Issue。只有负责人、依赖或交付边界需要独立跟踪时再拆分。

## 分支与评审

功能、修复和文档分支沿用 `feat/<issue>-<topic>`、`fix/<issue>-<topic>`、`docs/<issue>-<topic>`，仓库配置使用 `chore/<issue>-<topic>`。提交说明写明意图，可使用 `feat`、`fix`、`docs`、`test`、`ci`、`chore` 类型。

按 [PR 模板](.github/pull_request_template.md)填写变更目的、关联 Issue、验证记录和兼容性影响，邀请至少一名其他成员人工 Review。PR 以 `main` 为目标分支，待 `CI 结果` 通过、讨论处理完成及人工批准后合并。

需求基线变更先提交需求变更 Issue，记录原需求、新需求、原因、工期及数据/API/测试影响、审批人和生效版本。需求基线使用 `srs-v1.0.0`，产品增量使用 `v0.1.0`、`v0.2.0`、`v0.3.0`。AI 辅助工作按实际记录使用范围、人工核验和修改或拒绝情况。

## CI 与本地验证

[CI 配置](.github/workflows/ci.yml) 在 push、PR 和手动触发时运行。仓库检查通过后并行验证两个 Go 模块与 Web，后端作业还运行独立进程金标准。三个作业均成功后运行 [Compose 合成源烟测](deploy/smoke_ci.py)。汇总时要求每个作业成功，跳过也视为未通过。烟测依赖 CI 专用空卷、SFTP 配置和临时目录。对普通开发环境使用 [README 的隔离演练](README.md#浏览器人工测试)。

在根目录用 Python 3 检查本地文档引用、模型、课程交付清单以及发布和迁移核验工具。

```sh
python Documentation/check_links.py
python -m unittest discover -s Documentation -p "test_check_links.py"
python models/check_models.py
python Documentation/Delivery/check_delivery.py
python -m unittest discover -s Documentation/Delivery -p "test_check_delivery.py"
python -m unittest discover -s deploy -p "test_*.py"
```

新增或移动文档时，同步更新[文档目录](Documentation/README.md)和引用它的章节链接。[链接检查](Documentation/check_links.py)验证本地路径及维护范围内 Markdown 的井号标题，跳过围栏代码块和外部网址。修改[交付索引](Documentation/Delivery/README.md)时从清单重新生成。

Markdown 使用以下命令检查。

```sh
npx --yes markdownlint-cli2@0.24.0
```

图源与 SVG 同步提交，属性、操作及模型引用的校验范围和渲染命令见 [models 导航](models/README.md)。该检查已接入文档 CI，结构校验不替代人工语义评审。

[Markdown 配置](.markdownlint-cli2.jsonc) 保留长中文段落和现有表格写法，原始课程资料 `Documentation/CourseMaterials/` 作为引用资料排除。后续维护的项目文档均参与检查。

Go 版本从各模块的 `go.mod` 读取。分别在 `engine/` 和 `backend/` 执行以下命令。

```sh
gofmt -l .
go mod verify
go vet ./...
go test -race -covermode=atomic '-coverprofile=coverage.out' ./...
go build ./...
git diff --exit-code -- go.mod go.sum
```

`gofmt -l .` 输出应为空。CI 保存各 Go 模块覆盖率报告 14 天，覆盖声明按测试计划记录实际范围与结果。

前端使用 Node.js 24、npm 和提交到仓库的 `frontend/package-lock.json`。在 `frontend/` 执行以下命令。

```sh
npm ci
npm run typecheck
npm test
npm run build
git diff --exit-code -- package.json package-lock.json
```

`npm test` 使用 Vitest 单次运行。修改查询、会话或全局样式时检查 1440px 和 375px，覆盖键盘、请求取消、断网重试与会话失效。遇到工具链或依赖变更，在各 Go 模块执行 `go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...`，前端执行 `npm audit`，注明扫描日期和实际结果。网络扫描与离线构建分别记录。

性能测试的固定输入、命令和比较方法见[维护回归](Documentation/Testing/WP-17_维护回归与性能对比.md)。基准使用同一工具链，耗时与分配量均保留，先核对结果摘要再解释数据。

浏览器业务闭环使用[隔离回归入口](Documentation/Testing/WP-17_隔离浏览器回归.md)。安装锁定测试依赖和 Chromium、构建前端及后端后，在仓库根目录运行 `python3 deploy/browser_regression.py <后端产物>`；脚本创建临时库及随机回环端口，禁止用工作实例替代。

## 独立进程回归

在仓库根目录执行以下 PowerShell 命令。测试脚本创建临时库和随机回环端口，关闭外部采集和通知。Go 构建产物放在临时目录。Linux 可在 `backend/` 使用 CI 的命令。

```powershell
$binary = Join-Path $env:TEMP ("netsentinel-" + [guid]::NewGuid() + ".exe")
Push-Location backend
try { go build -o $binary ./cmd/server } finally { Pop-Location }
if ($LASTEXITCODE) { throw "构建失败" }
python deploy/benchmark_pipeline.py $binary --check-only
```

先核对内置规则与夹具，再补齐缺失规则。两种输入规模都须产生 9 条告警、82 条证据，重跑全部复用。修改查询时另运行 `python deploy/benchmark_pipeline.py $binary --queries`，交替检查完整和摘要列表。切勿用生产实例执行烟测。

## GitHub 配置维护

Issue 表单和 PR 模板放在 `.github/`。Dependabot 每周一北京时间 09:00 检查 GitHub Actions、两个 Go module 与 npm 依赖更新，React 相关依赖成组提交更新 PR。

GitHub 仓库以 `main` 为默认集成分支。2026-11-26 通过分支保护 API 核验，经典分支保护要求通过 PR 集成、至少一项批准评审、处理完全部讨论、分支与 `main` 保持最新且 `CI 结果` 通过。新提交使已有批准失效，禁止强制推送和删除 `main`，管理员同样受保护规则约束。团队要求由至少一名其他成员完成人工评审。

[Project #4](https://github.com/users/Double-Cloth/projects/4) 的自定义「工作流状态」依次为 Backlog、Ready、In Progress、In Review、Done。系统自带 `Status` 的 Todo、In Progress、Done 用于辅助显示。三个产品增量对应的 Milestone 已创建，目标与验收依据见 [详细项目计划书](Documentation/Planning/01_详细项目计划书.md#63-版本与变更约定)。

测试夹具使用授权脱敏日志或确定性合成数据。提交前检查差异和凭据，运行数据及构建输出按 `.gitignore` 管理。
