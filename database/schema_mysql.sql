-- Skema MySQL Modern untuk GoMarket / Bediler Indonesia (v6)
-- Tabel gm_* dibuat otomatis oleh Backend Go saat dijalankan,
-- dan tidak mengganggu tabel bawaan blw_* dari bedileri_toko.sql.

CREATE DATABASE IF NOT EXISTS `bedileri_toko`
  CHARACTER SET utf8mb4
  COLLATE utf8mb4_unicode_ci;

USE `bedileri_toko`;

CREATE TABLE IF NOT EXISTS `gm_users` (
  `id` VARCHAR(64) PRIMARY KEY,
  `nama` VARCHAR(190) NOT NULL,
  `email` VARCHAR(190) NOT NULL UNIQUE,
  `no_hp` VARCHAR(64) NOT NULL DEFAULT '',
  `password_hash` TEXT NOT NULL,
  `role` VARCHAR(20) NOT NULL DEFAULT 'user',
  `auth_provider` VARCHAR(20) NOT NULL DEFAULT 'local',
  `google_sub` VARCHAR(190) NOT NULL DEFAULT '',
  `avatar` TEXT NOT NULL,
  `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  INDEX `idx_gm_users_role` (`role`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `gm_categories` (
  `id` INT AUTO_INCREMENT PRIMARY KEY,
  `legacy_id` INT NOT NULL DEFAULT 0,
  `slug` VARCHAR(160) NOT NULL UNIQUE,
  `nama` VARCHAR(160) NOT NULL,
  `icon` VARCHAR(255) NOT NULL DEFAULT ''
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `gm_products` (
  `id` VARCHAR(64) PRIMARY KEY,
  `legacy_id` INT NOT NULL DEFAULT 0,
  `slug` VARCHAR(220) NOT NULL UNIQUE,
  `nama` VARCHAR(255) NOT NULL,
  `kategori` VARCHAR(120) NOT NULL,
  `harga` BIGINT NOT NULL,
  `original_price` BIGINT NOT NULL DEFAULT 0,
  `variants_json` LONGTEXT NOT NULL DEFAULT '[]',
  `berat_gram` INT NOT NULL DEFAULT 500,
  `stok` INT NOT NULL DEFAULT 0,
  `toko_nama` VARCHAR(160) NOT NULL DEFAULT '',
  `toko_kota` VARCHAR(120) NOT NULL DEFAULT 'Jakarta Pusat',
  `deskripsi` MEDIUMTEXT NOT NULL,
  `foto` TEXT NOT NULL,
  `fotos_json` LONGTEXT NOT NULL DEFAULT '[]',
  `aktif` TINYINT(1) NOT NULL DEFAULT 1,
  `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  INDEX `idx_gm_products_kategori` (`kategori`),
  INDEX `idx_gm_products_aktif` (`aktif`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `gm_vouchers` (
  `id` VARCHAR(64) PRIMARY KEY,
  `code` VARCHAR(80) NOT NULL UNIQUE,
  `type` VARCHAR(24) NOT NULL,
  `value` BIGINT NOT NULL,
  `max_discount` BIGINT NOT NULL DEFAULT 0,
  `min_purchase` BIGINT NOT NULL DEFAULT 0,
  `usage_limit` INT NOT NULL DEFAULT 0,
  `per_user_limit` INT NOT NULL DEFAULT 0,
  `start_date` DATETIME NULL,
  `end_date` DATETIME NULL,
  `allow_stacking` TINYINT(1) NOT NULL DEFAULT 0,
  `active` TINYINT(1) NOT NULL DEFAULT 1,
  `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `gm_voucher_redemptions` (
  `id` BIGINT AUTO_INCREMENT PRIMARY KEY,
  `voucher_code` VARCHAR(80) NOT NULL,
  `order_id` VARCHAR(64) NOT NULL UNIQUE,
  `user_id` VARCHAR(64) NOT NULL DEFAULT '',
  `buyer_email` VARCHAR(190) NOT NULL DEFAULT '',
  `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  INDEX (`voucher_code`),
  INDEX (`voucher_code`, `user_id`),
  INDEX (`voucher_code`, `buyer_email`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `gm_orders` (
  `id` VARCHAR(64) PRIMARY KEY,
  `user_id` VARCHAR(64) NOT NULL DEFAULT '',
  `buyer_email` VARCHAR(190) NOT NULL DEFAULT '',
  `status` VARCHAR(40) NOT NULL,
  `items_json` LONGTEXT NOT NULL,
  `buyer_json` LONGTEXT NOT NULL,
  `shipping_json` LONGTEXT NOT NULL,
  `payment_json` LONGTEXT NOT NULL,
  `tracking_json` LONGTEXT NOT NULL,
  `subtotal` BIGINT NOT NULL DEFAULT 0,
  `shipping_fee` BIGINT NOT NULL DEFAULT 0,
  `unique_code` BIGINT NOT NULL DEFAULT 0,
  `grand_total` BIGINT NOT NULL DEFAULT 0,
  `voucher_code` VARCHAR(80) NOT NULL DEFAULT '',
  `product_discount` BIGINT NOT NULL DEFAULT 0,
  `voucher_discount` BIGINT NOT NULL DEFAULT 0,
  `delivered_at` DATETIME NULL,
  `completed_at` DATETIME NULL,
  `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  INDEX `idx_gm_orders_user_id` (`user_id`),
  INDEX `idx_gm_orders_buyer_email` (`buyer_email`),
  INDEX `idx_gm_orders_status` (`status`),
  INDEX `idx_gm_orders_created_at` (`created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `gm_settings` (
  `setting_key` VARCHAR(64) PRIMARY KEY,
  `value_json` LONGTEXT NOT NULL,
  `updated_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `gm_sliders` (
  `id` VARCHAR(64) PRIMARY KEY,
  `judul` VARCHAR(255) NOT NULL DEFAULT '',
  `subjudul` TEXT NOT NULL,
  `badge` VARCHAR(80) NOT NULL DEFAULT '',
  `gambar` TEXT NOT NULL,
  `link_url` TEXT NOT NULL,
  `cta_text` VARCHAR(80) NOT NULL DEFAULT '',
  `show_overlay` TINYINT(1) NOT NULL DEFAULT 1,
  `urutan` INT NOT NULL DEFAULT 1,
  `aktif` TINYINT(1) NOT NULL DEFAULT 1,
  `start_at` DATETIME NULL,
  `end_at` DATETIME NULL,
  `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  INDEX `idx_gm_sliders_aktif_urutan` (`aktif`, `urutan`),
  INDEX `idx_gm_sliders_dates` (`start_at`, `end_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;

CREATE TABLE IF NOT EXISTS `gm_campaigns` (
  `id` VARCHAR(64) PRIMARY KEY,
  `judul` VARCHAR(255) NOT NULL,
  `pesan` MEDIUMTEXT NOT NULL,
  `channel` VARCHAR(20) NOT NULL DEFAULT 'both',
  `target` VARCHAR(30) NOT NULL DEFAULT 'all',
  `custom_targets` TEXT NOT NULL,
  `gambar` TEXT NOT NULL,
  `link_url` TEXT NOT NULL,
  `cta_text` VARCHAR(100) NOT NULL DEFAULT '',
  `status` VARCHAR(24) NOT NULL DEFAULT 'DRAFT',
  `total_targets` INT NOT NULL DEFAULT 0,
  `sent_email` INT NOT NULL DEFAULT 0,
  `failed_email` INT NOT NULL DEFAULT 0,
  `sent_wa` INT NOT NULL DEFAULT 0,
  `failed_wa` INT NOT NULL DEFAULT 0,
  `logs_json` LONGTEXT NOT NULL,
  `last_sent_at` DATETIME NULL,
  `created_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  `updated_at` DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
  INDEX `idx_gm_campaigns_status` (`status`),
  INDEX `idx_gm_campaigns_created` (`created_at`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci;
