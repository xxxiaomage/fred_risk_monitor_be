package main

import (
	"fmt"
	"log"
	"os"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/joho/godotenv"
)

func main() {
	// 加载环境变量
	godotenv.Load()

	// 初始化数据库
	db, err := initDB()
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}
	defer db.Close()

	// 创建数据库表
	if err := createTables(db); err != nil {
		log.Fatalf("Failed to create tables: %v", err)
	}

	// 初始化 Gin 路由
	router := gin.Default()

	// 添加 CORS 中间件
	router.Use(corsMiddleware())

	// 健康检查
	router.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{
			"status": "ok",
			"time":   time.Now(),
		})
	})

	// API 路由组
	api := router.Group("/api")
	{
		// FRED 数据相关的路由
		fred := api.Group("/fred")
		{
			fred.GET("/indicators", getIndicatorsHandler(db))
			fred.GET("/indicator/:seriesId", getIndicatorHandler(db))
			fred.GET("/sentiment", getSentimentHandler(db))
			fred.GET("/sentiment/history", getSentimentHistoryHandler(db))
		}

		// 新闻相关的路由
		news := api.Group("/news")
		{
			news.GET("/events", getNewsEventsHandler(db))
			news.GET("/events/:date", getNewsEventsByDateHandler(db))
		}
	}

	// 启动定时任务
	go startDataCollectionScheduler(db)

	// 启动服务器
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	fmt.Printf("Server running on port %s\n", port)
	if err := router.Run(":" + port); err != nil {
		log.Fatalf("Failed to start server: %v", err)
	}
}

// CORS 中间件
func corsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
		c.Writer.Header().Set("Access-Control-Allow-Credentials", "true")
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type, Content-Length, Accept-Encoding, X-CSRF-Token, Authorization, accept, origin, Cache-Control, X-Requested-With")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS, GET, PUT, DELETE")

		if c.Request.Method == "OPTIONS" {
			c.AbortWithStatus(204)
			return
		}

		c.Next()
	}
}
