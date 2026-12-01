# OhoPinky 项目说明

这里写的是 **xuegao-tzx/pinky** 这条分支现在的样子。桌面应用叫 OhoPinky，从 [DIYgod/pinky](https://github.com/DIYgod/pinky) 分出来：手机怎么连、网关和 `phone_*` 工具仍沿用上游，这条分支加上了可导入的 Skill、应用内模型、内嵌浏览器和自动化 CR，并改了本机打包方式。

窗口标题和安装包是 OhoPinky。界面里不少句子仍写 Pinky，例如「交给 Pinky」「设置 › 智能体」。下文用界面上的名字。

英文文档都还在。设备协议和每个 MCP 参数仍以英文为准；下面只概括这条分支多出来的行为，并链到还适用的英文笔记。[docs/DESIGN.md](../DESIGN.md) 是上游动笔时的草稿，不能单独当成现在这套系统。

## 先看哪一篇

| 想了解 | 文档 |
| --- | --- |
| 各块是什么、怎么连在一起 | [架构](architecture.md) |
| 手机任务、Skill、装包、自动化 CR 怎么走 | [流程](flows.md) |

## 这条分支实际多了什么

- **Skill。**「设置 › 自动化」导入带 `SKILL.md` 的目录。OhoPinky 复制到自己的文件夹里再跑。工具是 `skill_list`、`skill_read`、`skill_run`。导入、开启、「从源目录重新同步」和「刷新」之后，**每一行**各做一次就绪检查，不是整页一张环境表。
- **环境。**就绪检查和 `skill_run` 按「进程 → 该 Skill → 全局 → 登录 shell」取值。登录 shell 的环境会缓存。
- **应用内模型。**「交给 Pinky」和远程的 `run_agent_task` 用「设置 › 智能体」里保存的服务。手机任务可以用 `phone_*`（有几项模型自己拿不到，见架构）。纯桌面代码审查不连手机，只用 `skill_*` 和 `webview_*`。
- **自动化 CR。**侧栏在「浏览器」和「设置」之间。GitLab 的 Webhook 进来以后，代码 CR 在电脑上跑，自动化测试在选中的手机上跑。两边可以并行，各写一份报告。「活动」里的 CR 记录和手机任务用同一套日期分组和时间格式。
- **审批开关。**应用和 `pinky daemon` 启动时打开 `Unrestricted`：策略层不再为付款、安装、输入等停下来问你，敏感应用也不再整屏隐藏。规则文件还在磁盘上；没开这个开关的测试网关仍走原来的询问逻辑。
- **没有应用内更新。**窗口启动时不接更新器，侧栏不查新版本。
- **Tailscale 界面已去掉。**`internal/tailnet` 和对应页面不在这条分支里。英文 [docs/away-from-home.md](../away-from-home.md) 里若还写 Tailscale，那是上游笔记。

仓库不附带某台工作电脑上的公司 Skill 正文。需要的话，把本机目录导入即可。代码里如果按固定 id 去找某个 Skill，只是「本机已经导入并开启时才会用到」。

## 数据放在哪

设了 `PINKY_HOME` 时，用它下面的 `config`、`data`、`run`。否则：

| 系统 | 位置 |
| --- | --- |
| macOS | `~/Library/Application Support/OhoPinky`。第一次启动会从旧的 `Pinky` 目录迁一次 |
| Windows | 配置在 `%APPDATA%\OhoPinky`，数据在 `%LOCALAPPDATA%\OhoPinky` |
| Linux | `~/.config/OhoPinky`、`~/.local/share/OhoPinky`，以及运行时目录下的 `OhoPinky` |

和这条分支有关的文件：`skills.json` 与 `skills/<id>/`、`skill-env.json`、`skill-global-env.json`、`skill-check.json`、`app-routes.yaml`、`automation-cr.json`、`reports/`。每台手机在电脑上的文件夹是数据目录里的 `files/<手机 id>/`。

「设置 › 高级」可以导出、导入整份备份（`.ohopinky.zip`），里面包含 Skill 的环境变量。值只留在本机，不要写进仓库。

## 英文对照

- Skill、路由、内嵌浏览器、签名：[docs/notes/automation.md](../notes/automation.md)
- 自动化 CR 与报告：[docs/notes/automation-cr.md](../notes/automation-cr.md)
- `phone_*` 参数：[docs/mcp.md](../mcp.md)
- 给外部 Agent 的英文说明：[docs/SKILL.md](../SKILL.md)
- 开发约定和真机安全：[docs/WORKING.md](../WORKING.md)
