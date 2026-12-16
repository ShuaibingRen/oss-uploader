# Oss Uploader

完整解压后运行 OssUploader.exe。包内也保留兼容旧快捷方式的 HuabioUploader.exe，两者为同一程序。请在当前用户可写目录使用。

点击“账号配置 / AK”，填写受限账号 AK、Secret、地域、Bucket 名称和目录前缀。旧账号默认沿用 experimental-data-receiver 和 huabio/，无需更改现有 OSS 权限。其他项目填写其已授权的目标位置。账号配置修改后只影响新任务，历史任务继续原目标。

账号凭证采用 Windows DPAPI 加密保存在当前用户目录。为了兼容旧版，用户数据目录仍是 %LOCALAPPDATA%\HuabioUploader\，其中 AK、任务、日志和断点继续保留。不要把账号配置分发给其他人。

更新目录已内置为 https://shuaibingren.github.io/oss-uploader/updates/ ，无需填写即可点击“检查更新”，未配置 OSS 账号也可以更新。旧配置中的空地址自动采用默认值，已有自定义地址继续优先使用，清空地址可恢复默认。旧版 1.2.0、1.3.0 可直接检查更新，重启原启动程序后显示 Oss Uploader。更新文件中的旧产品前缀和签名标识保留用于升级兼容，不影响界面名称和可配置的 OSS 目标。

选择已结束采集的源目录后，核对目标地址，再开始上传。已有远端目录会先按精确相对路径和字节数比对，确认后只补传缺失或大小不同的文件，仅远端存在的文件保留。不会计算实验数据的 CRC64，同大小内容损坏不在核验范围内。

账号配置的新任务默认使用 ossutil 1.7.19，-j 5、--parallel=8、--disable-crc64。运行时使用临时配置，结束后删除。再次打开时可在历史任务继续，旧命令的分片断点未自动导入。

上传任务默认开启 ossutil 的 info 原生日志。点击“账号配置 / AK”，将“ossutil 日志级别”改为 debug 并保存，可在下一次开始或继续任务时记录详细 HTTP 日志。排查结束后可切回 info，debug 日志占用空间较多。旧账号升级后自动使用 info，已有任务和分片断点保留。

点击“本机日志”可打开 %LOCALAPPDATA%\HuabioUploader\logs\。GUI 事件在 <任务ID>.jsonl，ossutil 日志在 <任务ID>\ossutil\，每次命令分别保存 ossutil.log、stdout.log、stderr.log 和 command.json。原生 debug 日志可能含鉴权信息，本机原始日志请勿直接外发。

点击“上传日志”会将所选任务的 GUI 日志、ossutil 原生日志、标准输出、错误输出及 tasks\<任务ID>\reports\ 中的错误报告打成 ZIP，上传到 oss://<Bucket>/<授权前缀>log/<任务ID>/<时间>.zip。例如 huabio/ 的日志仍在 huabio/log/ 内，只需现有上传权限。上传前遮蔽 AK、Token、Authorization 和签名，保留文件名、路径、错误码和 RequestId 用于排障。配置文件、实验数据和分片断点不打包，临时 ZIP 在上传结束后删除。本次日志上传命令自身的日志会包含在下一次诊断包中。

升级前未生成的 ossutil 日志无法补回，旧任务仍可上传已有 GUI 日志。开启 debug 后需再次开始或继续任务，才能记录新的失败详情。

从此版本起自动轮转和清理本地日志：GUI 日志、每次命令的 ossutil.log、stdout.log、stderr.log 达到 8 MiB 后轮转，各保留 .1、.2 两份备份，诊断 ZIP 会包含这些备份。原生日志每 5 秒检查一次，并在命令结束后检查，突发写入时可能临时超出阈值。轮转以复制最近 8 MiB 后截断原文件实现，不重启 ossutil；并发写入期间可能丢失少量日志行，因此日志用于排障，不作为完整审计记录。

程序启动时和运行期间每分钟检查本地 logs/ 及 tasks/<任务ID>/reports/，删除超过 14 天的文件；总量超过 512 MiB 时优先删除最旧文件。正在使用、正在打包及最近两分钟修改的日志受保护，总量可暂时超过清理目标。空日志目录也会清理。此策略只管理本机日志和错误报告，保留账号、任务、断点及数据，不清理 OSS 上已上传的诊断 ZIP。

同时修正 ossutil 1.7.19 的原生日志位置，使其归入对应任务的命令目录。升级时将程序目录中旧的 ossutil-1.7.19/ossutil.log 最近 8 MiB 移至 logs/legacy/ 后移除旧文件；该共享旧日志不能按任务区分，可在“本机日志”中查看，此后受自动清理管理。
