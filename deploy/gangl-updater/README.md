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

安装完成后，在网站管理员版本菜单刷新。更新来源显示为 GanglAPI 发布版本时，即可使用按钮。

首次安装如果下载失败，完成网络或镜像权限配置后，可以重新执行同一安装命令。已有部署设置会保留。

## 日常操作

- 修改源码并推送 main 后自动验证、构建和发布，网页更新无需重复编译。
- 新的官方版本能够自动合并且通过测试时会生成本站版本。
- 同一个 Sub2API 版本下的定制改动也会形成新发布，使用镜像摘要和递增发布编号区分。
- VPS 每五分钟检查本站的新发布；更新面板每两秒同步安装进度。
- 更新中页面可能短暂断开，更新面板会重新连接。浏览器关闭不会取消 VPS 更新。
- 使用 root 拥有的 systemd 服务操作 Docker。应用容器仅挂载通信目录，不能访问 Docker socket。

## 排查

```sh
sudo systemctl status gangl-updater
sudo journalctl -u gangl-updater -n 100 --no-pager
```

配置位于 /etc/gangl-updater/config.json，附加 Compose 文件位于 /var/lib/gangl-updater/compose-updater.json。手工运行 Compose 时，需要同时指定原 Compose 文件和该附加文件，才能保留更新通信目录和当前选定的镜像摘要。

更新失败后服务会尝试恢复原应用镜像。数据库迁移可能无法直接回退，因此不会自动把数据库覆盖成旧备份。若原镜像也无法启动，状态会明确显示恢复失败，需要根据备份和日志恢复。升级前备份同时保留数据库 dump、应用数据 tar 及 Compose 配置，备份目录仅 root 可读。

升级服务自身的代码随本次源码提供。将 deploy/gangl-updater/agent.py 更新到 /opt/gangl-updater/agent.py 后，重启 gangl-updater 服务即可。
