# Huabio Uploader

Windows 上传助手，当前版本为 **1.3.0**。

[下载 Windows 完整安装包](https://github.com/ShuaibingRen/oss-uploader/releases/download/v1.3.0/HuabioUploader-1.3.0-Windows-x64.zip) · [版本发布页](https://github.com/ShuaibingRen/oss-uploader/releases/tag/v1.3.0) · [更新站点](https://shuaibingren.github.io/oss-uploader/)

软件使用官方 ossutil 直接传输数据，支持 GUI 配置 AK、按相对路径和字节数补传、断点续传，以及接管以前手工上传的目录。已匹配文件跳过，远端额外文件保留。安装包内含官方 ossutil 1.7.19 和 2.4.1。

**在线升级**

已有 1.2.0 或更高版本时，暂停上传，在“账号配置 / AK”中填写“HTTPS 更新目录”：

```text
https://shuaibingren.github.io/oss-uploader/updates/
```

保存后点击“检查更新”。安装完成后完全退出，再打开原来的 HuabioUploader.exe。AK、上传任务和断点保存在本机用户目录。1.1.0 或更早版本需要先手动解压完整安装包升级一次。

软件验证 Ed25519 发布签名和 SHA-256。现有客户端通过 Pages 下载更新，Releases 用于下载安装包。实验室不需要 GitHub Token，也不需要改变 OSS 权限。

[在线升级验证结果](VERIFICATION.md)

文件大小核验无法识别同大小的内容损坏。Windows 程序已交叉编译，实际桌面操作和重启仍需实机验证。本仓库仅分发软件与签名清单，不保存实验数据、访问密钥或签名私钥。
