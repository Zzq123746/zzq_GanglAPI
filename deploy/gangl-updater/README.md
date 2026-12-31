# GanglAPI 网页更新

管理员在版本菜单点击“立即更新”后，VPS 更新服务会下载本站发布的镜像、暂停应用、备份数据库及站点文件、切换镜像并确认健康状态。备份位于 /var/lib/gangl-updater/backups。

GitHub Actions 每 5 分钟安排一次官方正式版检查，实际开始时间受 GitHub 排队影响。检测到新版本后，GanglAPI Upstream Sync 根据固定的官方基线合并源码，保留本仓库的发布流程。云端会尝试解决互不重叠的相邻行改动和已核对的网关冲突。升级分支通过 GanglAPI Release 验证后自动合并到 main，再验证并发布镜像。管理员在网页选择安装时间，本地开发机可以关机。

无法自动处理的冲突会保留为草稿 PR。更新 main 上的合并规则会触发重试，机器人只自动处理仍保留原始补丁的草稿。手动处理时请同步更新版本文件与 `.github/gangl/upstream.json`，将 PR 标记为可合并后在升级分支运行 GanglAPI Release 的 `verify_only` 流程。升级分支的自动验证失败后会在下次检测时重试一次，若仍失败请查看 Actions 日志。

如果机器人已将官方升级合并到 main，更新包仍未发布，定时任务会检查对应提交的发布记录。合并超过 3 分钟仍无发布任务时补启动，失败或超时的任务最多自动重试一次。已取消的任务保持取消。

VPS 更新服务每 5 分钟检查 GanglAPI 发布包。管理员后台在标签页可见时每分钟刷新版本角标，切回标签页也会检查。打开版本菜单后由更新面板刷新状态。只有点击“立即更新”才会开始安装。

## 首次启用

需要在 GitHub 和 VPS 各配置一次。

1. 首次使用 fork 仓库时，进入仓库 Actions 页面启用工作流。然后在 Settings → Actions → General 底部勾选 Allow GitHub Actions to create and approve pull requests。仓库规则必须允许通过验证后的升级 PR 合并。
2. 将这次改动推送到 main，等待 GanglAPI Release 完成。如果推送时 Actions 尚未启用，启用后在 Actions → GanglAPI Release → Run workflow 选择 main，保持 verify_only 不勾选。发布结果包括 GHCR 镜像和包含 gangl-update.json 的 Release。
3. 确认 VPS 上 Docker Compose 可用，且应用由 Compose 管理。安装器读取当前应用容器的项目名、服务名及 Compose 文件位置。
4. 在 VPS 用 root 下载发布页面附带的安装包并运行。安装包与发布镜像属于同一版本。

```sh
(
set -eu
mkdir -p /root/gangl-updater-setup
cd /root/gangl-updater-setup
curl -fL --retry 3 https://github.com/Zzq123746/zzq_GanglAPI/releases/latest/download/gangl-updater.tar.gz -o gangl-updater.tar.gz
curl -fL --retry 3 https://github.com/Zzq123746/zzq_GanglAPI/releases/latest/download/gangl-updater.sha256 -o gangl-updater.sha256
sha256sum -c gangl-updater.sha256 && tar -xzf gangl-updater.tar.gz
python3 install.py --container sub2api --postgres-container sub2api-postgres --update-now
)
```

若 VPS 上已有本仓库源码，也可在源码根目录运行：

```sh
sudo python3 deploy/gangl-updater/install.py --container sub2api --postgres-container sub2api-postgres --update-now
```

安装器识别现有端口、环境变量和数据卷，用附加 Compose 文件挂载更新通信目录。请先确认应用容器名和数据库容器名与实际部署一致。

GHCR 首次创建的镜像可能为私有。可在 GitHub 个人主页 → Packages → ganglapi → Package settings 将镜像设为 Public；若保留私有，则在 VPS 用 root 运行 docker login ghcr.io，配置具有 read:packages 权限的令牌。源码仓库若为私有，还需为安装器提供具有该仓库 Contents 读取权限的 GANGL_GITHUB_TOKEN。长期使用时在 /etc/gangl-updater/environment 设置该变量，文件权限保持 600。令牌不应进入源码、聊天或截图。

安装完成后，在网站管理员版本菜单刷新。更新来源显示为 GanglAPI 发布版本时，即可使用按钮。安装器同时启用 `gangl-disk-guard.timer`，每 5 分钟检查 VPS 磁盘、数据库、内存和 Swap，并定期清理本站旧镜像。

首次安装如果下载失败，完成网络或镜像权限配置后，可以重新执行同一安装命令。已有部署设置会保留。

## 日常操作

- 修改源码并推送 main 后自动验证、构建和发布，网页更新无需重复编译。
- 新的官方版本能够自动合并且通过测试时会生成本站版本。
- 同一个 Sub2API 版本下的定制改动也会形成新发布，使用镜像摘要和递增发布编号区分。
- VPS 默认每 5 分钟检查本站发布。服务复用未变更且已验证的发布清单。GitHub 返回限流信息时会按建议时间重试，网页会显示原因。
- 下载前检查 Docker 分区和备份分区。停服前按 PostgreSQL 当前数据库大小与应用数据目录大小估算备份空间，另留 2 GiB。估算不足时终止更新并保留当前应用运行。实际写入还受并发写入和镜像大小影响。
- 新部署通过 Compose 轮转应用、PostgreSQL 和 Redis 的容器日志，每个容器最多 3 个 10 MiB 文件。已有部署下一次应用更新时会为未限大小的 json-file 应用日志补上轮转配置。已有数据库及 Redis 容器保持原配置。
- 更新中页面可能短暂断开，更新面板会重新连接。浏览器关闭不会取消 VPS 更新。
- 使用 root 拥有的 systemd 服务操作 Docker。应用容器仅挂载通信目录，不能访问 Docker socket。

## 排查

```sh
sudo systemctl status gangl-updater
sudo journalctl -u gangl-updater -n 100 --no-pager
```

配置位于 /etc/gangl-updater/config.json，附加 Compose 文件位于 /var/lib/gangl-updater/compose-updater.json。手工运行 Compose 时，需要同时指定原 Compose 文件和该附加文件，才能保留更新通信目录和当前选定的镜像摘要。

更新失败后服务会尝试恢复原应用镜像。数据库迁移可能无法直接回退，因此不会自动把数据库覆盖成旧备份。若原镜像也无法启动，状态会明确显示恢复失败，需要根据备份和日志恢复。升级前备份同时保留数据库 dump、应用数据 tar 及 Compose 配置，备份目录仅 root 可读。

## 更新中心与备用检测

在管理员版本菜单查看已安装的镜像版本、Sub2API 官方正式版和 VPS 最近确认的 GanglAPI 发布包。镜像从本版起带有 `-r` 发布编号。旧镜像没有编号时只显示基础版本。应用在管理员访问时读取 GitHub 云端运行记录，匿名访问缓存 15 分钟，配置可读取 Actions 的 `UPDATE_GITHUB_TOKEN` 后缓存 1 分钟。云端状态仅供查看，安装资格由宿主服务确认。云端任务失败、检测延迟、冲突草稿和接口异常会在管理员页面提示。页面关闭时不会发出站内弹窗。

每次 main 发布成功后还会复查官方版本。验证期间 main 有新提交时，机器人将新提交合并回自己的升级分支，重新验证新的提交。互不重叠的相邻替换可包含新增行。冲突涉及同一段逻辑时会停止自动合并，保留分支供检查。

### 升级现有 VPS 服务

网页更新只替换应用镜像。独立检测和数据库恢复命令由宿主服务提供。已有部署请在空闲时按上方下载步骤校验并解包，在解包目录以 root 运行 `python3 install.py`，省略 `--update-now`。安装器保留已有配置并重启服务。无需重复安装应用。

### VPS 资源保护

在后台打开「VPS 资源」，查看各分区剩余空间、数据库与写入日志、备份、Docker 镜像、内存及最近一次清理。页面把共用同一文件系统的目录合并展示。更新中心的告警也可直接跳转。宿主机通过共享目录中的 `resources.json` 提供摘要，应用无需访问 Docker 套接字。页面可见时每分钟刷新，超过 15 分钟未采集会显示数据已过期。

已有站点需要同时升级应用和宿主机更新服务。使用同一发布页中的 `gangl-updater.tar.gz` 和 `gangl-updater.sha256`，在空目录校验并解压后执行 `python3 install.py`。安装器保留原有设置并启动一次资源检查。若面板没有数据，先核对下方定时器和服务日志。

旧版守护脚本即使定时器正常，也可能只写入宿主机的 `disk-status.json`。升级后可用 `docker exec sub2api ls -l /run/gangl-updater/resources.json` 在应用容器内检查采集文件。宿主机上的对应目录由 `/etc/gangl-updater/config.json` 的 `bridge` 字段指定。

鹈鹕渲染结束后，应用镜像会通过 Tini 回收失去父进程的 Chromium 和 FFmpeg 子进程。已有 Docker init 的容器继续使用原有配置。更新应用镜像并替换容器后，执行 `docker exec sub2api cat /proc/1/comm` 可以看到 `tini` 或 `docker-init`。安装宿主机更新服务不会替换正在运行的旧应用镜像。

#### 保护措施

- 宿主机每 5 分钟检查系统、Docker、备份、PostgreSQL、WAL、应用和 Redis 所在文件系统。按实际挂载位置识别目录及命名卷。使用率达到 80% 预警，达到 90% 严重告警。数据库容器停止会触发严重告警，读不到数据目录会提示检查。
- 同时记录数据目录、WAL 和更新备份的实际占用。WAL 通常包含在数据库目录内，统计时请勿重复相加。数据库和备份增大时请核对增长原因和可用空间，必要时扩容或将备份移至其他存储。
- 可用内存降至 10% 或 Swap 使用率达到 70% 时预警，降至 5% 或 Swap 使用率达到 90% 时严重告警。固定大小的 Swap 文件使用率上升并不表示文件本身变大。
- 默认每轮最多清理 5 个创建超过 7 天的本站镜像，同时校验来源标签和仓库。保留当前版本、上一回滚镜像以及任何容器引用的镜像。更新、恢复和中断待恢复时跳过清理。保留数据卷、数据库、WAL 和构建缓存。不会截断日志。
- 自动轮换本站更新服务创建的备份，保留最新 3 份通过完整性检查的备份，并额外保护当前回滚点、已恢复副本所用备份及无法确认的目录。只在有轮换候选时校验数据库归档的 SHA-256。手工备份及其他备份服务的文件不在清理范围内。校验不能替代实际恢复演练。
- 任一受监测分区达到 85% 后暂停鹈鹕生成和视频修复。达到 90% 后再暂停账号质量指纹检测、渠道自动探测与测速、普通访问日志入库。计费、管理员操作审计、警告和错误日志、过期清理继续运行。全部受监测分区可确认低于 75% 时恢复。采集失败不会自动解除已生效的保护。以上阈值独立于告警配置。
- 保护只能减少额外写入。业务数据增长、其他软件占用或两次检查间突发写入仍可能耗尽磁盘。持续预警时请尽快核对明细并扩容。请勿直接删除 PostgreSQL 数据或 WAL 文件。
- 告警变化和恢复会写入宿主机日志，持续异常默认每 6 小时重复一次。需要外部通知时，在 `/etc/gangl-updater/environment` 配置接收 JSON 的 HTTPS Webhook。消息含主机路径和容量信息，请选择可信的接收端。发送失败会在下一轮重试。
- 以下设置均为可选项，修改后下一次检查自动读取。

```sh
GANGL_DISK_WARN_PERCENT=80
GANGL_DISK_CRITICAL_PERCENT=90
GANGL_DISK_IMAGE_RETENTION_DAYS=7
GANGL_DISK_ALERT_REPEAT_MINUTES=360
GANGL_DISK_CHECK_PATH=/
# 可选。每次告警状态变化时向 HTTP(S) 地址发送 JSON。
# GANGL_DISK_ALERT_WEBHOOK_URL=https://example.invalid/disk-alert
```

查看状态和日志：

```sh
systemctl status gangl-disk-guard.timer
systemctl start gangl-disk-guard.service
journalctl -u gangl-disk-guard.service -n 100 --no-pager
cat /var/lib/gangl-updater/disk-status.json
```

升级服务每 15 分钟独立检查一次官方正式版。若需要在 GitHub 调度延迟时自动补触发，请在 VPS 的 `/etc/gangl-updater/environment` 中单独配置 `GANGL_SYNC_DISPATCH_TOKEN`，文件限 root 读取。使用仅限本仓库的细粒度令牌，授予 [Actions 写权限](https://docs.github.com/en/rest/actions/workflows#create-a-workflow-dispatch-event)。保持原有只读令牌不变。不要把此令牌放到应用容器或浏览器。配置完成后在无更新任务时运行 `systemctl restart gangl-updater`。

官方版本领先已发布包、近期无同步或发布任务时，VPS 可请求在 main 运行 GanglAPI Upstream Sync，每 30 分钟最多触发一次。没有令牌时仅检测，GitHub 定时任务和发布后复查照常执行。VPS 检测不会触发安装。

#### 数据库自动清理

| 内容 | 默认保留期限 | 检查时间 |
| --- | --- | --- |
| 鹈鹕作品的 HTML、封面和视频 | 48 小时 | 后端进程启动时检查，之后每分钟 |
| 指纹与作品评分历史 | 72 小时 | 同上 |
| API 请求明细 | 60 天 | 约每 6 小时，按站点时区的自然日清理 |
| 管理员操作日志 | 60 天 | 启动约 5 分钟后首次检查，之后每 24 小时，每批最多 5000 条 |

检查只删除到期内容。缩短期限后，下次清理将覆盖已经过期的旧数据。升级把原来的 90 天请求记录和 180 天审计日志默认设置迁移到 60 天，保留其他自定义值和显式永久保留设置。配置文件中显式覆盖的期限仍然生效。面板显示当前进程最近检查时读取到的期限。历史清理保留参考作品、调度状态和未结束批次的去重信息，不删除用户、余额、订单或订阅。数据库可复用腾出的空间，磁盘上的文件不一定立即变小。

### 从已校验的数据库备份恢复

以下步骤仅用于故障恢复。新版本服务在镜像切换前检查数据库归档目录并记录 SHA-256。保留足够空间容纳一个完整的数据库副本。恢复前暂停对外写入、核对操作编号和备份时间，确认站点使用 Compose 中的 `DATABASE_DBNAME` 选择 PostgreSQL 数据库。容器自定义配置、外部数据库和 Redis 缓存需单独确认。请先处理未完成的更新。

1. 在 VPS 以 root 进入维护时段，停止更新服务。用面板显示的操作编号代替 OPERATION。

```sh
systemctl stop gangl-updater
python3 /opt/gangl-updater/agent.py --restore-copy OPERATION
```

2. 命令会核对校验值，在新库中以单事务还原数据。确认命令成功，再核对打印的库名、数据和当前应用版本是否兼容。若只需检查备份，跳过切换，直接重新启动服务。
3. 确定要让网站使用副本时，将 NAME 替换为上一步打印的完整库名。应用会重启。备份后写入的数据仍在原库，切换后网站看不到这些写入。此操作不会合并新数据，也不会恢复 Redis 或应用文件。

```sh
python3 /opt/gangl-updater/agent.py --activate-copy OPERATION --confirm-database NAME
```

4. 无论是否切换，结束时均运行 `systemctl start gangl-updater` 并确认应用健康。若切换健康检查失败，服务会尝试重新使用原连接。切换前的覆盖配置保存在相应备份目录的 `before-activation.json`。原数据库与副本均保留。核实数据并处理缓存后再恢复网站写入。
