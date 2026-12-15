-- Skema PostgreSQL Siap Produksi (Skala Trafik Besar)

CREATE TABLE IF NOT EXISTS users (
    id VARCHAR(64) PRIMARY KEY,
    nama VARCHAR(160) NOT NULL,
    email VARCHAR(180) UNIQUE NOT NULL,
    no_hp VARCHAR(32) DEFAULT '',
    password_hash TEXT DEFAULT '',
    role VARCHAR(20) NOT NULL DEFAULT 'user',         -- 'user' atau 'admin'
    auth_provider VARCHAR(20) NOT NULL DEFAULT 'local', -- 'local' atau 'google'
    google_sub VARCHAR(128) UNIQUE,
    avatar TEXT DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_users_role ON users(role);

CREATE TABLE IF NOT EXISTS products (
    id VARCHAR(64) PRIMARY KEY,
    slug VARCHAR(160) UNIQUE NOT NULL,
    nama VARCHAR(255) NOT NULL,
    kategori VARCHAR(80) NOT NULL,
    harga BIGINT NOT NULL,
    berat_gram INT NOT NULL DEFAULT 500,
    stok INT NOT NULL DEFAULT 0,
    toko_nama VARCHAR(150) NOT NULL,
    toko_kota VARCHAR(100) NOT NULL,
    deskripsi TEXT,
    foto TEXT,
    aktif BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_products_kategori ON products(kategori);
CREATE INDEX IF NOT EXISTS idx_products_aktif ON products(aktif);

CREATE TABLE IF NOT EXISTS orders (
    id VARCHAR(64) PRIMARY KEY,
    user_id VARCHAR(64) REFERENCES users(id) ON DELETE SET NULL,
    status VARCHAR(40) NOT NULL,
    buyer_json JSONB NOT NULL,
    shipping_json JSONB NOT NULL,
    payment_json JSONB NOT NULL,
    subtotal BIGINT NOT NULL,
    shipping_fee BIGINT NOT NULL,
    unique_code BIGINT NOT NULL DEFAULT 0,
    grand_total BIGINT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_orders_user_id ON orders(user_id);
CREATE INDEX IF NOT EXISTS idx_orders_status ON orders(status);
CREATE INDEX IF NOT EXISTS idx_orders_created_at ON orders(created_at DESC);

CREATE TABLE IF NOT EXISTS order_items (
    id BIGSERIAL PRIMARY KEY,
    order_id VARCHAR(64) NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
    product_id VARCHAR(64) NOT NULL,
    nama VARCHAR(255) NOT NULL,
    harga BIGINT NOT NULL,
    berat_gram INT NOT NULL,
    qty INT NOT NULL,
    subtotal BIGINT NOT NULL
);

CREATE TABLE IF NOT EXISTS app_settings (
    key VARCHAR(64) PRIMARY KEY,
    value_json JSONB NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
