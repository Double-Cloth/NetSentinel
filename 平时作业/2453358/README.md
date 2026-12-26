# 童文景的软件工程平时作业

学号 2453358，2026–2027 学年第一学期。

| 题目 | 报告 | 随附材料 |
| --- | --- | --- |
| 需求分析 | [第一题.pdf](第一题.pdf) | [交班情景推演](images/q1-handover.png) |
| 设计 | [第二题.pdf](第二题.pdf) | [两种旧表单的处理结果](images/q2-contract.png) |
| Harness 实践 | [第三题.pdf](第三题.pdf) | [个人源码](src/)和[实测截图](images/) |

## 实践环境

参考第八次课《实践闯关》增强版第 6–25 页和 [deepseek-harness 对应版本](https://github.com/deepseek-ai/deepseek-harness/tree/22f5e5ba5fe4990824a6d5101e75d752763d9ac0)。本次使用 Windows、Node.js 26.13.1、pnpm 11.28.5、Python 3.13.15。下面的 PowerShell 命令从本目录开始。需要独立空目录，避免把上游源码、运行时配置或依赖放入小组仓库。

```powershell
$src = (Resolve-Path ./src).Path
$lab = 'D:\dsh-lab-2453358'
git clone https://github.com/deepseek-ai/deepseek-harness.git "$lab/course"
Set-Location "$lab/course"
git checkout --detach 22f5e5ba5fe4990824a6d5101e75d752763d9ac0
pnpm install --frozen-lockfile
$env:DSH_SKIP_CUA_HELPER_BUILD = '1'
pnpm run build
```

## 第一关

```powershell
New-Item -ItemType Directory -Force tmp
Copy-Item "$src/01-cordis" tmp/cordis-tutorial -Recurse
Push-Location tmp/cordis-tutorial
node --import tsx ../../vendor/cordis/bin.js
$env:FAIL_APPLY = '1'
node --import tsx ../../vendor/cordis/bin.js
"exit = $LASTEXITCODE"
Remove-Item Env:FAIL_APPLY
node --import tsx ../../vendor/cordis/bin.js
Pop-Location
```

对照[第一关截图](images/01-cordis.png)。错误分支由插件主动打印错误消息再抛出异常。此次启动器退出码仍为 0，须一起看问候语是否出现。

## 第二关

```powershell
Copy-Item "$src/02-web" scratch-plugin -Recurse
$env:DSH_HOME = "$lab/home"
$env:DSH_TELEMETRY_DISABLED = '1'
pnpm dsh web --patch ./scratch-plugin/cordis.yml --no-open
```

若检出位置不同，先把 [cordis.yml](src/02-web/cordis.yml) 中的绝对路径替换为本机插件路径，使用正斜杠。仅在本机浏览器打开启动器给出的登录链接，登录后再截屏，避免泄露临时令牌。确认插件输出后用 Ctrl+C 停止服务。

## 第三关

保留第二关的配置，用 [工具插件](src/03-tool/my-plugin.ts) 替换入口。本次使用 LM Studio 自带的 llama-server 和已安装的 GPT-OSS 20B。本地模型服务与 dsh 共用一次性 API 密钥，网络只走本机回环。配置示例只包含环境变量名。

1. 在独立终端给 `$model` 指定本地模型文件，给 `$keyFile` 指定项目外只含临时密钥的文件路径。启动本机推理服务。

   ```powershell
   llama-server -m $model --alias gpt-oss-20b-lab --host 127.0.0.1 --port 12345 --api-key-file $keyFile --no-webui --jinja --ctx-size 24576 --parallel 1 --n-gpu-layers 10 --batch-size 256 --ubatch-size 128 --flash-attn on --load-mode mmap --threads 9 --no-warmup
   ```

2. 将 [模型配置](src/03-tool/model.yml) 作为一个条目加入实验环境的 `$env:DSH_HOME/profiles/web/cordis.patch.yml`。在运行 dsh 的终端为 `$keyFile` 指定同一文件路径，执行以下命令。若按课件使用 DeepSeek 云端模型，可省略本机模型服务与本地配置，改用自己的 `DEEPSEEK_API_KEY`。

```powershell
Copy-Item "$src/03-tool/my-plugin.ts" scratch-plugin/src/my-plugin.ts
$env:LAB_LOCAL_KEY = (Get-Content -Raw -LiteralPath $keyFile).Trim()
pnpm dsh web --patch ./scratch-plugin/cordis.yml --no-open
```

选择具备工具调用能力的模型和隔离工作区。在新会话中输入 `Use the greet tool to greet Ada. 只调用一次 greet，随后逐字返回工具结果。`，展开工具卡核对参数与实际返回值。

## 第四关

先在空目录中执行 `git init`，将[规则](src/04-roster/AGENTS.md)和[验收脚本](src/04-roster/check_schedule.py)放在根目录。把[排班反例](src/04-roster/cases/overnight.html)复制到那里，命名为 `schedule.html`。选择该工作区，运行 `python check_schedule.py`。脚本会报告小林周一夜班接周二早班，退出码为 1。把这行输出交给 Agent，要求只对调周二早、午班，保持规则和验收脚本不变。

我拒绝了 dsh 申请的完整访问权限，在独立终端运行脚本。[模型初稿](src/04-roster/cases/agent-first.html)通过了六项检查，但改动了 16 个班次。我保留了蓝白表格，调整窄屏间距，按原表恢复无关班次后又加了一次[逐格比较](src/04-roster/cases/compare.py)。以下命令可离线检查[最终页面](src/04-roster/schedule.html)，只需 Python 标准库。

```powershell
Set-Location "$src/04-roster"
python check_schedule.py
python cases/compare.py
```

两条命令都应返回 0。第一条验证排班规则，第二条核对模型初稿的改动数并确认最终排班仅对调周二早、午班。详见[实测结果](images/04-pass.png)。

## 资料与 AI 辅助

前两题依据[个人需求分析记录](../../Documentation/Reflections/需求分析问题2453358-童文景.md)、[团队 AI 使用报告](../../Documentation/Delivery/AI使用报告.md)、[ADR-012](../../Documentation/ADR/012_告警处置事务与幂等.md)与[接口契约](../../Documentation/Design/API契约_v1.md)整理。Codex 辅助核对项目记录、设计对照情景、编写插件与检查脚本、修正页面、运行验证、截图和排版。第三、四关还通过 dsh 调用了本机模型。
