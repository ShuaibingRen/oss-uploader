# Oss Uploader

Windows OSS 上传助手，支持配置 AK、Bucket 和目录前缀，按文件路径和字节数补传，断点续传，以及接管手工上传的目录。

[下载最新完整安装包](https://github.com/ShuaibingRen/oss-uploader/releases/latest) · [更新站点](https://shuaibingren.github.io/oss-uploader/)

默认更新目录已内置为 https://shuaibingren.github.io/oss-uploader/updates/ ，无需手动填写即可检查更新，自定义地址仍可在账号配置中设置。旧版 Huabio Uploader 1.2.0 或更高版本可以直接检查更新。旧数据目录、任务和断点保留，新安装启动 OssUploader.exe。

[安装说明](INSTALL.md) · [自动发布流程](AUTOMATION.md)

源代码位于 src/。修改 src/、scripts/、INSTALL.md、VERSION 或发布工作流并提交到 main 后，GitHub Actions 会先执行 Linux 和 Windows 测试，成功后自动选择更高版本、构建签名、发布 Releases 并更新 Pages。更改实验室账号配置不需要发布新软件。

本仓库不保存 AK、实验数据或签名私钥。历史版本发布文件保留，以兼容旧客户端。
