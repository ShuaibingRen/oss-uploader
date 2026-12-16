# 1.3.0 发布验证

验证日期为 2026-12-16。

- GitHub Pages 的正式更新清单可通过 HTTPS 读取，版本为 1.3.0。
- 使用完整 1.2.0 安装包中提取的原始更新器源码，直接连接正式 Pages 地址，在线下载测试通过。
- 该测试验证 Ed25519 签名、SHA-256、完整 EXE 大小，以及启动器选择 1.3.0 的配置文件。
- 发布工作流验证清单签名和全部附件摘要后，成功发布 GitHub Release v1.3.0。
- 下载正式 Release 的完整 ZIP 后，其 SHA-256 和本地发布包一致。

更新 EXE 为 7,041,024 字节，SHA-256 为：

```text
1b402eca802b1486f55de8a0858c996f364157725aaa99754c05f0b4335ea0c4
```

完整 ZIP 为 20,950,413 字节，SHA-256 为：

```text
7368e725898da3eaca86d638cebb5151b0aa630e5281a3277003a2e3c6de0af0
```

原始 1.2.0 更新器的线上测试结果为：

```text
=== RUN   TestLiveUpgradeFrom12
已安装 1.3.0，重新打开 HuabioUploader.exe 后生效。
Live HTTPS download, Ed25519 signature, SHA-256, active selection and executable size verified
--- PASS: TestLiveUpgradeFrom12 (1.45s)
PASS
```

测试在 Linux 临时目录执行，未执行下载的 Windows EXE。Windows 原生界面点击、DPAPI 和退出后实际启动仍需 Windows 实机验证。

[正式发布页](https://github.com/ShuaibingRen/oss-uploader/releases/tag/v1.3.0) · [发布工作流](https://github.com/ShuaibingRen/oss-uploader/actions/runs/49815929882)
