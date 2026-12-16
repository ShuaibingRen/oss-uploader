# Oss Uploader

Windows OSS 上传助手，支持配置 AK、Bucket 和目录前缀，按文件路径和字节数补传，断点续传，以及接管手工上传的目录。

[下载最新完整安装包](https://github.com/ShuaibingRen/oss-uploader/releases/latest) · [更新站点](https://shuaibingren.github.io/oss-uploader/)

点击“检查更新”直接在浏览器打开 [下载页](https://shuaibingren.github.io/oss-uploader/)，下载新版后关闭软件，替换原目录中的 OssUploader.exe，再打开。安装包只保留 OssUploader.exe 作为 GUI 入口。用户数据保存在 %LOCALAPPDATA%\OssUploader\，旧目录自动迁移，账号、任务、日志和断点保留。

[安装说明](INSTALL.md) · [自动发布流程](AUTOMATION.md)

源代码位于 src/。修改 src/、scripts/、INSTALL.md、VERSION 或发布工作流并提交到 main 后，GitHub Actions 会先执行 Linux 和 Windows 测试，成功后自动选择更高版本、构建签名、发布 Releases 并更新 Pages。更改实验室账号配置不需要发布新软件。

本仓库不保存 AK、实验数据或签名私钥。历史版本发布文件保留，以兼容旧客户端。
