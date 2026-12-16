# Oss Uploader 1.4.0 自动发布验证

验证日期为 2026-12-16。[完整工作流](https://github.com/ShuaibingRen/oss-uploader/actions/runs/49821774978)已成功完成 Linux 和 Windows 原生测试、自动版本选择、构建签名、GitHub Releases 发布与 Pages 部署。

Windows 测试实际执行了 DPAPI 账号加解密、两版官方 ossutil、目录接管、分片续传和可配置目标检查。签名私钥仅通过 Actions Secret 提供，未提交到仓库或放入安装包。

正式更新目录 https://shuaibingren.github.io/oss-uploader/updates/ 返回 1.4.0。工作流已验证两个兼容下载名对应相同的签名程序。本地复现构建的 EXE 与 CI 构建摘要一致。

另外，使用 1.3.0 完整包中的原始更新器连接正式 Pages，实际下载 1.4.0，Ed25519 签名、SHA-256 和下次启动文件选择均通过。

```text
=== RUN   TestOldUpdaterToOssUploader
已安装 1.4.0，重新打开 HuabioUploader.exe 后生效。
Original 1.3.0 updater verified the live 1.4.0 Oss Uploader signature, digest and next-start selection
--- PASS: TestOldUpdaterToOssUploader (1.47s)
PASS
```

EXE SHA-256 为 `1f3d6b0be625682ed015427c791918f31df1cd7cc1789b834d64a264e971b803`。

完整 ZIP SHA-256 为 `ae1655fce932025230cb530c56b2e0163acdf3a5d95f3ecdd44a3b741ab8f5a7`。

Windows 原生测试已运行，实验室电脑上的窗口点击和实际重启升级尚未现场验证。旧文件名、签名消息及用户数据目录名称保留用于兼容，界面和新安装入口为 Oss Uploader。

[正式下载](https://github.com/ShuaibingRen/oss-uploader/releases/tag/v1.4.0) · [自动发布说明](AUTOMATION.md)
