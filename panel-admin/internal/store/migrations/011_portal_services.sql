ALTER TABLE portal_accounts ADD COLUMN mfa_version BIGINT NOT NULL DEFAULT 1, ADD COLUMN totp_cipher BLOB NULL, ADD COLUMN totp_enabled_at DATETIME(6) NULL, ADD COLUMN totp_last_step BIGINT NOT NULL DEFAULT -1;
CREATE TABLE portal_login_sessions (
 id CHAR(64) CHARACTER SET ascii COLLATE ascii_bin PRIMARY KEY,
 user_id BIGINT UNSIGNED NOT NULL,
 session_version BIGINT NOT NULL,
 ip VARCHAR(64) NOT NULL,
 user_agent VARCHAR(500) NOT NULL,
 created_at DATETIME(6) NOT NULL,
 last_seen_at DATETIME(6) NOT NULL,
 expires_at DATETIME(6) NOT NULL,
 revoked_at DATETIME(6) NULL,
 KEY portal_sessions_user(user_id,expires_at),
 KEY portal_sessions_expiry(expires_at)
) ENGINE=InnoDB;
CREATE TABLE portal_recovery_codes (
 user_id BIGINT UNSIGNED NOT NULL,
 code_hash CHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 used_at DATETIME(6) NULL,
 PRIMARY KEY(user_id,code_hash)
) ENGINE=InnoDB;
CREATE TABLE support_tickets (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 user_id BIGINT UNSIGNED NOT NULL,
 request_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 subject VARCHAR(150) NOT NULL,
 category VARCHAR(24) NOT NULL,
 status VARCHAR(24) NOT NULL,
 created_at DATETIME(6) NOT NULL,
 updated_at DATETIME(6) NOT NULL,
 closed_at DATETIME(6) NULL,
 UNIQUE KEY ticket_request(user_id,request_id),
 KEY ticket_user(user_id,updated_at),
 KEY ticket_status(status,updated_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE ticket_messages (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 ticket_id BIGINT UNSIGNED NOT NULL,
 sender_kind VARCHAR(8) NOT NULL,
 sender_id BIGINT UNSIGNED NOT NULL,
 body TEXT NOT NULL,
 request_id VARCHAR(64) CHARACTER SET ascii COLLATE ascii_bin NOT NULL,
 created_at DATETIME(6) NOT NULL,
 UNIQUE KEY ticket_message_request(ticket_id,sender_kind,sender_id,request_id),
 KEY ticket_message_order(ticket_id,id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE help_articles (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 title VARCHAR(150) NOT NULL,
 category VARCHAR(50) NOT NULL,
 client_key VARCHAR(40) NOT NULL DEFAULT '',
 platform VARCHAR(16) NOT NULL DEFAULT 'all',
 body MEDIUMTEXT NOT NULL,
 published BOOLEAN NOT NULL DEFAULT FALSE,
 sort_order INT NOT NULL DEFAULT 0,
 created_at DATETIME(6) NOT NULL,
 updated_at DATETIME(6) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE client_guides (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 client_key VARCHAR(40) CHARACTER SET ascii COLLATE ascii_bin NOT NULL UNIQUE,
 name VARCHAR(100) NOT NULL,
 platforms VARCHAR(100) NOT NULL,
 format VARCHAR(24) NOT NULL,
 import_scheme VARCHAR(24) NOT NULL,
 download_url VARCHAR(2048) NOT NULL,
 description TEXT NOT NULL,
 enabled BOOLEAN NOT NULL DEFAULT TRUE,
 sort_order INT NOT NULL DEFAULT 0,
 created_at DATETIME(6) NOT NULL,
 updated_at DATETIME(6) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
CREATE TABLE maintenance_notices (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 node_id BIGINT UNSIGNED NOT NULL DEFAULT 0,
 title VARCHAR(150) NOT NULL,
 body TEXT NOT NULL,
 starts_at DATETIME(6) NOT NULL,
 ends_at DATETIME(6) NULL,
 enabled BOOLEAN NOT NULL DEFAULT TRUE,
 created_at DATETIME(6) NOT NULL,
 updated_at DATETIME(6) NOT NULL,
 KEY maintenance_window(enabled,starts_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
INSERT INTO client_guides(client_key,name,platforms,format,import_scheme,download_url,description,enabled,sort_order,created_at,updated_at) VALUES
 ('flclash','FlClash','android,windows,macos,linux','mihomo','flclash','https://github.com/chen08209/FlClash/releases/latest','选择系统对应的安装包，安装后导入 Mihomo 格式订阅。',TRUE,10,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6)),
 ('clash-verge','Clash Verge Rev','windows,macos,linux','mihomo','clash','https://github.com/clash-verge-rev/clash-verge-rev/releases/latest','桌面客户端，使用 Mihomo 格式。导入后选择节点并开启系统代理或虚拟网卡。',TRUE,20,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6)),
 ('sing-box','sing-box','ios,android','singbox','sing-box','https://sing-box.sagernet.org/clients/','使用官方图形客户端和 sing-box 配置。首次连接时按系统提示授权 VPN。',TRUE,30,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6));
INSERT INTO help_articles(title,category,client_key,platform,body,published,sort_order,created_at,updated_at) VALUES
 ('FlClash：安装与订阅导入','客户端','flclash','all','1. 在客户端下载页面打开官方发布页，选择对应系统和架构的安装包。\n2. 登录用户中心，在我的订阅创建或启用订阅。\n3. 选择 FlClash，使用一键导入，或复制 Mihomo 格式的订阅链接到客户端的订阅导入页面。\n4. 更新订阅并选择节点，按系统提示允许 VPN 或系统代理。\n5. 服务续费或节点变化后更新订阅。部分协议受客户端内核版本限制，请查看面板兼容节点提示。',TRUE,10,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6)),
 ('Clash Verge Rev：桌面端开始使用','客户端','clash-verge','all','1. 从官方发布页安装适合 Windows、macOS 或 Linux 的客户端。\n2. 在我的订阅选择 Clash Verge Rev，使用一键导入或复制 Mihomo 订阅链接。\n3. 在客户端更新并启用订阅，选择节点。\n4. 根据需要启用系统代理或虚拟网卡模式，完成系统授权。\n5. 如一键导入未打开应用，手动复制链接到订阅导入页面。',TRUE,20,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6)),
 ('sing-box：手机端远程配置','客户端','sing-box','all','1. 从官方图形客户端页面找到适合 Apple 平台或 Android 的版本。\n2. 在我的订阅选择 sing-box，点击一键导入远程配置，也可手动新建远程配置并粘贴链接。\n3. 更新配置后启用，按系统提示允许 VPN。\n4. 在客户端面板选择节点，定期更新远程配置。\n5. 若客户端提示配置不兼容，请更新客户端并检查订阅页面的兼容节点说明。',TRUE,30,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6)),
 ('订阅安全与重置','账户','','all','订阅链接包含你的连接凭据，请勿公开分享。\n怀疑泄露时，在我的订阅重置链接与连接凭据，然后重新导入客户端。旧订阅链接立即失效，旧连接凭据在节点完成同步后失效。\n禁用订阅只停止配置下载，不会单独停止已经下载的连接配置。',TRUE,40,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6)),
 ('如何查看流量、在线 IP 和节点状态','使用说明','','all','服务状态页面展示自己的在线 IP、节点监听上报和维护提示。在线 IP 以节点最近 180 秒的上报为准，不等于即时在线检测。\n用量查询按 UTC 日期统计原始上传和下载流量，计费流量还受节点倍率影响，请以账户已用流量为准。\n节点没有上报或上报过期时，状态为未知或上报过期，不会显示虚构的延迟。需要帮助时可提交工单。',TRUE,50,UTC_TIMESTAMP(6),UTC_TIMESTAMP(6));
CREATE TABLE mfa_reset_logs (
 id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
 user_id BIGINT UNSIGNED NOT NULL,
 admin_id BIGINT UNSIGNED NOT NULL,
 note VARCHAR(500) NOT NULL,
 ip VARCHAR(64) NOT NULL,
 created_at DATETIME(6) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
ALTER TABLE daily_usage ADD INDEX usage_user_day_node(user_id,day,node_id);
