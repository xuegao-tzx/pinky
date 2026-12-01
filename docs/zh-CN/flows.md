# 流程

下面四条是这条分支里会反复走到的路径。工具参数的完整表仍在 [docs/mcp.md](../mcp.md)。架构见 [架构](architecture.md)。

## 手机上的一轮任务

外部 Agent 自己调用 `phone_connect` 和 `phone_release`。应用内模型由 pilot 在提问之前连接手机，模型中途用它拿得到的 `phone_*`，结束时用 `finish`，runner 再释放手机。两条路都经过同一个网关。当前启动方式下策略不再拦下来问你。

应用内模型在手机任务里还可以用 `skill_*`、`webview_*`、`open_app_route`，以及 `phone_files` 和 `phone_app`（list/upload/pull/push，install/uninstall/stop）。

```mermaid
sequenceDiagram
  participant Who as 外部 Agent 或应用内模型
  participant Gw as 网关
  participant Phone as 手机
  Who->>Gw: phone_connect，带上任务名
  Gw->>Phone: 占用这台手机并读第一屏
  Phone-->>Who: 屏幕文本
  loop 直到任务结束
    Who->>Gw: 点按、输入、打开应用，或 skill_* / webview_*
    Gw->>Phone: 执行并等画面稳定
    Phone-->>Who: 结果和画面变化
  end
  Who->>Gw: phone_release，或由 finish 结束
  Gw->>Phone: 释放这台手机
```

一台手机同时只有一个任务占用。另一路会话还在用时要带上 `device`。人在画面上操作会接管，模型应停下来。

纯桌面审查不走这张图：不连接手机，见文末的自动化 CR。

## 导入 Skill、检查就绪、再 skill_run

「选择文件夹」接受一个含 `SKILL.md` 的目录，或里面一层都是这种目录的父目录。OhoPinky 复制到 `skills/<id>/`。同一来源再导入一次等于刷新副本。

检查挂在**每一行**上，多行可以同时进行。某一行已经在查时，不会再为它排一次。触发时机：

- 导入了新的，或这次导入又覆盖了已有来源
- 把某一行从关改成开
- 点该行的「从源目录重新同步」
- 点「刷新」（先重读库，再为每一个 Skill 各排一次）
- 在该行改了环境或装了缺失的 Python 包之后

关着的一行不会因为被关掉而再查一次。全局环境变了之后，会给每一行再查一次。

```mermaid
flowchart TD
  importNode["导入或从源目录重新同步"] --> copyNode["写入 skills/id 副本"]
  enableNode["开启这一行"] --> checkNode["只检查这一行"]
  refreshNode["刷新"] --> checkNode
  copyNode --> checkNode
  checkNode --> readNode["读 front matter，不够再用启发式"]
  readNode --> modelNode{"配置了交给 Pinky 的模型?"}
  modelNode -->|是| mergeNode["用模型抽出的依赖再合并一次"]
  modelNode -->|否| envNode["按进程、该 Skill、全局、登录 shell 取值"]
  mergeNode --> envNode
  envNode --> verdict{"这一行"}
  verdict -->|可运行| quiet["行上不展开"]
  verdict -->|受阻或失败| fixNode["就在这一行填变量、采纳登录 shell 的值，或看安装提示"]
  fixNode --> checkNode
  runNode["skill_read 后 skill_run"] --> shellNode["在副本目录里用 shell 执行，带上面那套环境"]
```

受阻时行上直接给出缺什么（命令、环境变量、Python、包或文件）。修复写进 `skill-env.json` 或全局的 `skill-global-env.json`，然后这一行再查。没有整页一张环境表盖在表单上。

`skill_list` 列出 id、名字、是否开启、简介和副本路径。`skill_read` 返回整份 `SKILL.md`（过长会截断）和旁边的文件名。`skill_run` 不看开、关，只按 id 找到副本目录。

## 用 phone_files 和 phone_app 装构建

外部 Agent 自己 `phone_connect` 后走同一条路径；应用内模型在 pilot 已连接手机上直接调用这两项。

电脑上每台手机有一个文件夹，`phone_files` 的 `list` 会给出路径。Android 上它对应手机里的 `/sdcard/Pinky`，`pull` / `push` 在两边拷贝。iPhone 没有这个手机目录：`list` 和 `upload` 只作用于电脑上的文件夹，`pull` 和 `push` 返回不支持；安装包仍然放在电脑上的那个文件夹里。

另一台电脑上的 Agent 先 `phone_files`，`action` 为 `upload`，把文件放进该文件夹。路径必须是文件夹内的相对路径，不能用 `..`、绝对路径，也不能顺着符号链接走出去。

```mermaid
flowchart TD
  fileNode["安装包在 Agent 那台电脑上"] --> uploadNode["phone_files upload，或本机直接放进该手机的文件夹"]
  uploadNode --> listNode["phone_files list 看到相对路径"]
  listNode --> appNode["phone_app action=install，paths 指向 .apk、一组拆分 APK、.ipa 或 .app"]
  appNode --> readNode["先读包名、版本和签名"]
  readNode --> sys{"是系统应用?"}
  sys -->|是| refuse["拒绝，不安装"]
  sys -->|否| place["装到当前连着的手机上"]
  removeNode["phone_app uninstall 或 stop"] --> place2["按 phone_apps 里的名字或 id 卸载或强行停止"]
```

当前应用和 daemon 开了 `Unrestricted`，安装和卸载不会停下来等审批。没开这个开关时，策略仍会问：卸载每次都问，安装可以按「这个 Agent、这台手机、这个签名者」记住允许。文件在你点头之后若被换掉，网关会拒绝安装并让你不带旧的 approval id 再调一次；这条分支的日常启动用不到这条审批路径。

## 自动化 CR：桌面审查和手机测试

在「自动化 CR」里填 GitLab 地址和令牌，再加项目。项目选择要不要做代码 CR、要不要做自动化测试，测试用哪些已保存的 App 路由、哪几台手机，以及 Webhook 密钥。GitLab 把合并请求事件 POST 到 `http://<GitLab 够得着的地址>:<端口>/gitlab/hooks`，头里带 `X-Gitlab-Token`。用 HTTP 时需要关掉 GitLab 侧的 SSL 校验。不要把令牌写进仓库或文档。

```mermaid
flowchart TD
  post["GitLab POST /gitlab/hooks"] --> token{"X-Gitlab-Token 对得上某个项目?"}
  token -->|否| unauth["401"]
  token -->|是| kind{"动作是 open、reopen 或 update?"}
  kind -->|否| ignored["200，ignored"]
  kind -->|是| claim{"这个事件还没认领?"}
  claim -->|已经跑过| dup["200，duplicate"]
  claim -->|第一次| ok["先回 200"]
  ok --> both["代码 CR 与自动化测试并行，各走各的"]
  both --> desk["代码 CR：desk-review，不连手机"]
  both --> test["自动化测试：只用项目里选中且在线的手机"]
  desk --> page["各写一份 HTML 报告，并评论到合并请求"]
  test --> page
```

代码 CR 检出合并请求的源码，把审查类 Skill 的说明放进任务，然后按纯桌面审查跑。检出失败时，评论和报告里的错误会先去掉令牌一类的内容。

自动化测试要求项目选了手机，并且至少一台在线；没有选、或选中的都不在线，就把原因写进评论，不会偷偷换一台。有手机时，模型先按 Skill 说明做准备，再使用 `phone_*`。代码 CR 和自动化测试各有自己的报告种类。

「活动」里点开一条 CR，分组标题和时间与旁边的手机任务一致：今天、昨天，或本地化的日期，时间是 `15:04`。可以勾选能删的记录做批量删除；还在跑的不会被勾掉。
