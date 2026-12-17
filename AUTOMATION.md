# 自动发布

源码提交到 main 会触发 .github/workflows/release.yml。两平台测试通过后，工作流读取 VERSION 中的最低版本，并与最新 Release 比较。最低版本较高时使用该版本，否则自动递增最新版本的补丁号。无需每次手动打包、上传附件或复制 Pages 文件。

程序签名沿用已有 Ed25519 公钥。仓库必须有名为 OSS_UPLOADER_SIGNING_KEY 的 Actions Secret，其内容是原 32 字节签名 seed 的 Base64。私钥只保存在受控本地环境和 GitHub Actions Secret。工作流不能从未签名的任意构建生成旧客户端信任的更新。

GitHub Pages 的 Source 需一次性切换为 GitHub Actions。发布任务在 Releases 成功后将新程序和清单写入 docs/，保留旧版本 EXE，再通过 Pages Actions 部署并验证正式 HTTPS 地址。自动提交只修改 docs，不会重复触发构建。

测试或签名失败时不会切换最新 Pages 清单。由于发布涉及 GitHub Release、Git 提交和 Pages 三个独立操作，Release 成功而 Pages 失败时可能暂时只在 Releases 可见，应检查失败日志后重跑，不要更改或重新生成签名私钥。发布步骤不回滚既有更新源。

新版发布的可执行文件和完整安装包均使用 Oss Uploader 名称。为兼容 1.2.0/1.3.0，签名消息继续使用 HuabioUploader，GitHub Pages 的 updates/ 目录继续提供旧客户端自动请求的文件名。新版的“检查更新”打开浏览器下载页。用户数据目录使用 OssUploader，首次运行会自动迁移旧 HuabioUploader 目录并保留 AK、任务和断点。
