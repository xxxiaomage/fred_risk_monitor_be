package main

import (
	"fmt"
	"os"
	"time"

	"github.com/jmoiron/sqlx"
	_ "github.com/go-sql-driver/mysql"
)

// 初始化数据库连接
func initDB() (*sqlx.DB, error) {
	dbUser := os.Getenv("DB_USER")
	dbPassword := os.Getenv("DB_PASSWORD")
	dbHost := os.Getenv("DB_HOST")
	dbPort := os.Getenv("DB_PORT")
	dbName := os.Getenv("DB_NAME")

	if dbUser == "" {
		dbUser = "root"
	}
	if dbHost == "" {
		dbHost = "localhost"
	}
	if dbPort == "" {
		dbPort = "3306"
	}
	if dbName == "" {
		dbName = "fred_monitor"
	}

	dsn := fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?parseTime=true&loc=UTC",
		dbUser, dbPassword, dbHost, dbPort, dbName)

	db, err := sqlx.Connect("mysql", dsn)
	if err != nil {
		return nil, err
	}

	db.SetMaxOpenConns(25)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)

	return db, nil
}

// 创建数据库表
func createTables(db *sqlx.DB) error {
	// FRED 指标数据表
	if _, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS fred_indicators (
			id INT AUTO_INCREMENT PRIMARY KEY,
			series_id VARCHAR(50) NOT NULL UNIQUE,
			name VARCHAR(255) NOT NULL,
			description TEXT,
			current_value DECIMAL(20, 4),
			previous_value DECIMAL(20, 4),
			change_percent DECIMAL(10, 4),
			last_updated DATETIME,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
			INDEX idx_series_id (series_id),
			INDEX idx_updated_at (updated_at)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
	`); err != nil {
		return err
	}

	// FRED 历史数据表
	if _, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS fred_observations (
			id INT AUTO_INCREMENT PRIMARY KEY,
			series_id VARCHAR(50) NOT NULL,
			observation_date DATE NOT NULL,
			value DECIMAL(20, 4),
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			UNIQUE KEY unique_observation (series_id, observation_date),
			INDEX idx_series_date (series_id, observation_date),
			FOREIGN KEY (series_id) REFERENCES fred_indicators(series_id) ON DELETE CASCADE
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
	`); err != nil {
		return err
	}

	// 市场情绪指数表
	if _, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS sentiment_index (
			id INT AUTO_INCREMENT PRIMARY KEY,
			sentiment_date DATE NOT NULL UNIQUE,
			risk_on_score DECIMAL(10, 4),
			risk_off_score DECIMAL(10, 4),
			confidence DECIMAL(10, 4),
			sentiment_type ENUM('risk_on', 'risk_off', 'neutral') DEFAULT 'neutral',
			details JSON,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
			INDEX idx_date (sentiment_date)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
	`); err != nil {
		return err
	}

	// 新闻事件表
	if _, err := db.Exec(`
		CREATE TABLE IF NOT EXISTS news_events (
			id INT AUTO_INCREMENT PRIMARY KEY,
			event_date DATE NOT NULL,
			title VARCHAR(500) NOT NULL,
			content TEXT,
			source VARCHAR(100),
			sentiment ENUM('positive', 'negative', 'neutral') DEFAULT 'neutral',
			impact_on_sentiment VARCHAR(50),
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			INDEX idx_date (event_date),
			INDEX idx_sentiment (sentiment)
		) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_unicode_ci
	`); err != nil {
		return err
	}

	return nil
}
