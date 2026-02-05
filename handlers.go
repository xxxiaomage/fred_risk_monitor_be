package main

import (
	"database/sql"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"
)

// 获取所有指标
func getIndicatorsHandler(db *sqlx.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		var indicators []struct {
			SeriesID      string         `db:"series_id"`
			Name          string         `db:"name"`
			Description   string         `db:"description"`
			CurrentValue  sql.NullFloat64 `db:"current_value"`
			PreviousValue sql.NullFloat64 `db:"previous_value"`
			ChangePercent sql.NullFloat64 `db:"change_percent"`
			LastUpdated   sql.NullTime    `db:"last_updated"`
		}

		err := db.Select(&indicators, `
			SELECT series_id, name, description, current_value, previous_value, change_percent, last_updated
			FROM fred_indicators
			ORDER BY series_id
		`)

		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		c.JSON(http.StatusOK, indicators)
	}
}

// 获取单个指标
func getIndicatorHandler(db *sqlx.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		seriesID := c.Param("seriesId")
		days := c.DefaultQuery("days", "30")

		daysInt, _ := strconv.Atoi(days)

		var indicator struct {
			SeriesID      string         `db:"series_id"`
			Name          string         `db:"name"`
			Description   string         `db:"description"`
			CurrentValue  sql.NullFloat64 `db:"current_value"`
			PreviousValue sql.NullFloat64 `db:"previous_value"`
			ChangePercent sql.NullFloat64 `db:"change_percent"`
			LastUpdated   sql.NullTime    `db:"last_updated"`
		}

		err := db.Get(&indicator, `
			SELECT series_id, name, description, current_value, previous_value, change_percent, last_updated
			FROM fred_indicators
			WHERE series_id = ?
		`, seriesID)

		if err == sql.ErrNoRows {
			c.JSON(http.StatusNotFound, gin.H{"error": "Indicator not found"})
			return
		}
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		// 获取历史数据
		var observations []struct {
			Date  string  `db:"observation_date"`
			Value float64 `db:"value"`
		}

		err = db.Select(&observations, `
			SELECT DATE_FORMAT(observation_date, '%Y-%m-%d') as date, value
			FROM fred_observations
			WHERE series_id = ? AND observation_date >= DATE_SUB(CURDATE(), INTERVAL ? DAY)
			ORDER BY observation_date ASC
		`, seriesID, daysInt)

		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		c.JSON(http.StatusOK, gin.H{
			"indicator":     indicator,
			"observations":  observations,
		})
	}
}

// 获取当前情绪指数
func getSentimentHandler(db *sqlx.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		date := c.DefaultQuery("date", time.Now().Format("2006-01-02"))

		sentiment, err := getSentimentIndexByDate(db, date)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		if sentiment == nil {
			c.JSON(http.StatusNotFound, gin.H{"error": "Sentiment data not found"})
			return
		}

		c.JSON(http.StatusOK, sentiment)
	}
}

// 获取情绪指数历史
func getSentimentHistoryHandler(db *sqlx.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		days := c.DefaultQuery("days", "30")
		daysInt, _ := strconv.Atoi(days)

		history, err := getSentimentIndexHistory(db, daysInt)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		c.JSON(http.StatusOK, history)
	}
}

// 获取新闻事件
func getNewsEventsHandler(db *sqlx.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		limit := c.DefaultQuery("limit", "20")
		limitInt, _ := strconv.Atoi(limit)

		var events []struct {
			ID                int       `db:"id"`
			EventDate         string    `db:"event_date"`
			Title             string    `db:"title"`
			Content           string    `db:"content"`
			Source            string    `db:"source"`
			Sentiment         string    `db:"sentiment"`
			ImpactOnSentiment string    `db:"impact_on_sentiment"`
		}

		err := db.Select(&events, `
			SELECT id, DATE_FORMAT(event_date, '%Y-%m-%d') as event_date, title, content, source, sentiment, impact_on_sentiment
			FROM news_events
			ORDER BY event_date DESC
			LIMIT ?
		`, limitInt)

		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		c.JSON(http.StatusOK, events)
	}
}

// 获取指定日期的新闻事件
func getNewsEventsByDateHandler(db *sqlx.DB) gin.HandlerFunc {
	return func(c *gin.Context) {
		date := c.Param("date")

		var events []struct {
			ID                int       `db:"id"`
			EventDate         string    `db:"event_date"`
			Title             string    `db:"title"`
			Content           string    `db:"content"`
			Source            string    `db:"source"`
			Sentiment         string    `db:"sentiment"`
			ImpactOnSentiment string    `db:"impact_on_sentiment"`
		}

		err := db.Select(&events, `
			SELECT id, DATE_FORMAT(event_date, '%Y-%m-%d') as event_date, title, content, source, sentiment, impact_on_sentiment
			FROM news_events
			WHERE event_date = ?
			ORDER BY id DESC
		`, date)

		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
			return
		}

		c.JSON(http.StatusOK, events)
	}
}
