# 架构

OhoPinky 仍是一个 Go 程序：网关、MCP 和 MyGo 窗口在同一个进程里。手机侧是 Android 伴侣应用，以及 iPhone 上按系统版本选用的系统服务或助手。这条分支在窗口里又接上了应用内模型、Skill 库、内嵌浏览器和 GitLab Webhook。

```mermaid
flowchart TB
  subgraph desk ["这台电脑上的 OhoPinky"]
    ui["窗口：手机、活动、浏览器、自动化 CR、设置"]
    gw["网关：会话、策略、历史"]
    pilot["应用内模型 pilot"]
    skills["Skill 副本"]
    browser["内嵌浏览器"]
    mcp["MCP：本机 socket，可选 HTTP"]
  end
  subgraph phones ["手机"]
    android["Android：adb、scrcpy、伴侣应用"]
    ios["iPhone：CoreDevice，或 iPhone 上的 Pinky / WebDriverAgent"]
  end
  person["使用的人"]
  ext["外部 Agent"]
  gitlab["GitLab"]
  model["设置里保存的模型服务"]

  person --> ui
  ui --> gw
  ui --> pilot
  ui --> browser
  ext --> mcp
  gitlab --> mcp
  pilot --> model
  pilot --> mcp
  mcp --> gw
  mcp --> skills
  mcp --> browser
  gw --> android
  gw --> ios
```

## 窗口

侧栏从上到下是手机列表、「活动」、「浏览器」、「自动化 CR」、「设置」。窗口标题是 OhoPinky。

- **手机**和**活动**沿用上游：投屏、接管、任务记录。活动里的手机任务会显示这次用了多少 token；服务报了价格时还有费用。这些数字只在本机。
- **浏览器**是嵌在窗口里的网页视图：macOS 上 WKWebView，Windows 上 WebView2，Linux 上 WebKit。Cookie 在网页引擎自己的存储里，退出再打开还在。没有窗口的 `pinky daemon` 没有这块视图，`webview_*` 会让你先打开 OhoPinky。
- **自动化 CR**管理 GitLab 实例和项目。运行记录出现在「活动」里，日期分组（今天、昨天、今年的日期、更早的年份）和时间（24 小时制 `15:04`）与手机任务相同，用的是同一个 `dayLabel`。
- **设置 › 自动化**导入 Skill、改全局环境、维护 App 路由。**设置 › 智能体**保存「交给 Pinky」的服务、密钥和远程 MCP。密钥在系统钥匙串或等价的凭据库里，不进仓库。

## 网关和 MCP

网关挡在工具和手机之间。应用和 `pinky daemon` 启动时设置 `Unrestricted` 和 `TrustNewAgents`：`Evaluate` 直接允许，`Blocked` 不隐藏应用，密码框也可以输入任务里给出的内容。因此当前这条启动路径**不会**为安装或卸载弹出审批。策略代码里，安装和卸载在未打开该开关时仍是 Ask（卸载每次都问）。解析安装目标时，系统应用在询问之前就会拒绝。

外部 Agent 用本机 socket（`pinky mcp` 只是转发）或 HTTP（默认示例地址 `127.0.0.1:7465`，路径 `/mcp`）调用全部 `phone_*`，外加这条分支的工具：

| 工具 | 谁用 | 做什么 |
| --- | --- | --- |
| `phone_*` | 外部 Agent；应用内模型只用其中一部分 | 连接、读屏、点按、文件、安装应用（应用内模型有 `phone_files`、`phone_app`，没有连接/释放与设备日志） |
| `skill_list` / `skill_read` / `skill_run` | 两边 | 列出、阅读、在 Skill 副本目录里执行命令 |
| `webview_*` | 两边，但要有窗口 | 操作内嵌浏览器 |
| `open_app_route` | 手机任务 | 按「设置 › 自动化」里的预设打开深链，不另问审批 |
| `run_agent_task` 及 `agent_task_status` / `wait` / `cancel` | 外部 Agent | 把一段自然语言交给应用内模型。模型自己看不到这组工具，避免再交一次 |

应用内模型通过内存里的 MCP 会话调用工具。它**拿不到** `phone_connect`、`phone_release`（runner 自己调用）、`phone_device`、`phone_logs`，也拿不到 `phone_task_*` 和 `run_agent_task`。它有 `phone_files` 和 `phone_app`，用来同步文件、安装/卸载/停止应用，包括自动化测试里装构建。

纯桌面审查再滤一层：只留 `skill_*`、`webview_*`、结束任务用的 `finish`，以及可选的 `remember`。系统提示会写明不要调用任何 `phone_*`。

上游 `phone_*` 的参数和状态码见 [docs/mcp.md](../mcp.md)。给外部 Agent 的循环说明见 [docs/SKILL.md](../SKILL.md)。

## Skill 库

`internal/skills` 读一个目录：目录里有 `SKILL.md` 就是一个 Skill；没有的话再往下一层找。Front matter 用 `---` 包住，至少有 `name` 和 `description`。

导入时复制到数据目录的 `skills/<id>/`。`skill_read` 和 `skill_run` 用的是这份副本，不是你原来的文件夹。「从源目录重新同步」会再复制一次。源目录丢了会留一条错误，不会把记录删掉。第二次启动不会再复制已经在的副本。旧的 `skills.json` 若还写着 `roots`，下次启动迁到副本；里面的 `code_review` 标记会被忽略，下次保存时去掉。

已开启的 Skill 会出现在「交给 Pinky」的第一条消息里。停用的仍留在副本里，`skill_list` 标成 disabled。

就绪检查看的是能不能在这台电脑上跑，不评写作质量。依赖来自 front matter，缺了再用保守的正文匹配；配置了「交给 Pinky」的模型时，还可以请模型从正文里抽出依赖，再合并：

| Front matter | 含义 |
| --- | --- |
| `requires_bins` 或 `requires-bins` | 要在 PATH 上的命令，逗号分隔 |
| `requires_env` 或 `requires-env` | 环境变量名 |
| `requires_pip` 或 `requires-pip` | Python 包 |
| `requires_python` | `true` 或 `1` 表示需要 Python |
| `requires_files` | 副本目录里的相对路径 |

环境按下面的顺序，先找到的非空值生效。`skill_run` 组环境时顺序相同：从进程环境出发，再用登录 shell、全局、该 Skill 的值补进程里没有的项，所以仍是进程优先。PATH 还会加上登录 shell 的目录，以及 OhoPinky 自带 adb 的目录。

```mermaid
flowchart LR
  proc["1. 进程环境"] --> per["2. 该 Skill 的 skill-env.json"]
  per --> glob["3. 全局 skill-global-env.json"]
  glob --> host["4. 登录 shell 的缓存"]
```

macOS 和 Linux 会跑一次交互式登录 shell（最多 5 秒）来填充第 4 步，结果缓存到进程结束。Windows 不跑登录 shell。界面能知道登录 shell 里有没有某个名字，修复时可以采纳，不必把值抄进文档。

`skill_run` 在副本目录里执行：Unix 用 `sh -c`，Windows 用 `cmd /c`，最长 2 分钟，标准输出和标准错误各保留约 256 KB。命令就是 Skill 让模型跑的那条，以启动 OhoPinky 的用户身份执行。

## 应用内模型

pilot 读的是「交给 Pinky」保存的服务、模型和密钥。一次任务有步数、时间和费用上限，等你操作的时间不算在内。桌面应用在跑；`pinky daemon` 也能跑，这样窗口关着时局域网客户端仍可以 `run_agent_task`。

手机任务：pilot 先 `phone_connect`，把第一屏和已开启 Skill 的目录放进第一条消息，再把 App 路由预设附在后面（和记忆笔记一样）。模型接着调用它拿得到的工具，最后用 `finish` 结束，runner 再 `phone_release`。

纯桌面审查：设备名用 `desk-review`，不调用 `phone_connect`。第一条消息说明合并请求的源码已经在磁盘上，只用 `skill_read` 和 `skill_run`。

代码 CR 只会挑已开启、名字或 id 像代码审查的 Skill（含 `code-review`、`code_review`、`cr-` 前缀，或单独一段叫 `review`）。一个都没有就停，并说明要先导入。自动化测试会按 id 寻找 `test-case-rag-plan`，若已开启再带上 `riding-tools`、`h5-ai-auto-test`。这些 id 的正文不在本仓库；没导入时，测试路径退回「已开启的 Skill」那份目录。

## 自动化 CR 和报告

可以保存多个 GitLab。每个实例有地址和访问令牌；项目挂在其中一个实例上，不重复存令牌。保存实例不会清掉项目、Webhook 密钥、选中的手机或过去的运行。项目上有代码 CR 和自动化测试两个开关，各自是「开启」和「关闭」。

Webhook 地址在自动化 CR 页，也在「设置 › 智能体 › 远程智能体」。地址若填的是本机回环，监听会改到所有网卡，这样 GitLab 才够得着；界面上仍显示你填的那个地址。MCP 默认仍要智能体令牌。关掉「要求智能体令牌」之后，HTTP 不再检查令牌，只应在你信任的网络上这样做。

处理函数核对 `X-Gitlab-Token`，先回答 HTTP 200，再在后台拉合并请求、跑模型、写报告、在合并请求上评论。关闭、合并和评论类的 hook 不启动运行。同一个事件 UUID，或同一组「项目 + 合并请求 + 动作 + 提交」，不会跑第二次。

报告是 HTML，放在数据目录的 `reports/`。任务结束（完成、失败或取消）后，`run_agent_task` 的结果里带 `report_url`。页面可以用报告链接上的参数打开，也可以用 MCP 的 Bearer 令牌打开。模型生成的 HTML 若包在代码围栏里，会被剥掉再落盘。

## 打包

包名是 `OhoPinky.app`，标识是 `ink.xcl.ohopinky`。

本机 `make app` 只在 macOS 上打出**当前架构**的应用和一张磁盘映像。源码版本仍是 `0.0.0-dev` 时，版本号用打包当时的台北时间 `YYYY.MMDD.HHMM`，不改 `cmd/pinky/mygo.json`。

`scripts/dist.sh darwin` 在一台 Mac 上各打一份 arm64 和一份 amd64，得到两个应用和两张磁盘映像（`pinky-<版本>-arm64.dmg` 与 `pinky-<版本>-amd64.dmg`）。脚本用 `lipo -archs` 确认每一份只有对应架构，不会把两份合成一个通用二进制。

签名身份不写在仓库里，按这个顺序取：`SIGN`、`PINKY_SIGN_IDENTITY`、`CODESIGN_IDENTITY`、`mygo.json` 里的 `macos.signingIdentity`。都没有就是 `-`，只给这台 Mac 用的临时签名。[docs/notes/automation.md](../notes/automation.md) 里的 `Apple Development: Your Name (TEAMID)` 是占位，要换成 `security find-identity -v -p codesigning` 打出来的那一行。

`scripts/dist.sh` 默认会公证。本地试这条分支时加上 `NOTARIZE=0`。`scripts/release.sh build` 也默认不公证。`make release` 仍会公证，并且身份还是 `-` 时直接拒绝。

不要把证书、公证配置或团队编号写进仓库。`scripts/release.sh` 默认的发布仓库名仍是上游，不要用它去给上游发版。
