package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
)

// 指标评分结果
type IndicatorScore struct {
	SeriesID string  `json:"series_id"`
	Name     string  `json:"name"`
	Value    float64 `json:"value"`
	Score    float64 `json:"score"` // -100 (强烈 Risk-Off) 到 100 (强烈 Risk-On)
	Signal   string  `json:"signal"` // "risk_on" 或 "risk_off"
}

// 情绪指数结果
type SentimentResult struct {
	Date           string           `json:"date"`
	RiskOnScore    float64          `json:"risk_on_score"`
	RiskOffScore   float64          `json:"risk_off_score"`
	OverallScore   float64          `json:"overall_score"` // -100 到 100
	Confidence     float64          `json:"confidence"`
	SentimentType  string           `json:"sentiment_type"` // "risk_on", "risk_off", "neutral"
	IndicatorScores []IndicatorScore `json:"indicator_scores"`
}

// 计算单个指标的分数
func calculateIndicatorScore(config IndicatorConfig, value float64) (float64, string) {
	// 根据指标类型判断 Risk-On/Risk-Off 信号
	// VIX: 低于 15 是 Risk-On，高于 20 是 Risk-Off
	// 利差: 低于阈值是 Risk-On，高于阈值是 Risk-Off
	// 汇率: 根据方向判断
	// 股市: 高于阈值是 Risk-On，低于阈值是 Risk-Off

	var score float64
	var signal string

	// 简化的评分逻辑
	if value < config.RiskOnThreshold {
		score = 100 * (1 - (value / config.RiskOnThreshold))
		signal = "risk_on"
	} else if value > config.RiskOffThreshold {
		score = -100 * ((value - config.RiskOffThreshold) / (config.RiskOffThreshold * 0.5))
		if score < -100 {
			score = -100
		}
		signal = "risk_off"
	} else {
		// 在阈值之间，线性插值
		midpoint := (config.RiskOnThreshold + config.RiskOffThreshold) / 2
		if value < midpoint {
			score = 100 * (1 - (value / midpoint))
			signal = "risk_on"
		} else {
			score = -100 * ((value - midpoint) / (config.RiskOffThreshold - midpoint))
			signal = "risk_off"
		}
	}

	if score > 100 {
		score = 100
	} else if score < -100 {
		score = -100
	}

	return score, signal
}

// 计算并存储情绪指数
func calculateAndStoreSentimentIndex(db *sqlx.DB) error {
	// 获取最新的指标数据
	var indicators []struct {
		SeriesID string  `db:"series_id"`
		Name     string  `db:"name"`
		Value    float64 `db:"current_value"`
	}

	err := db.Select(&indicators, `
		SELECT series_id, name, current_value 
		FROM fred_indicators 
		WHERE current_value IS NOT NULL
	`)
	if err != nil {
		return err
	}

	if len(indicators) == 0 {
		return fmt.Errorf("no indicator data available")
	}

	// 计算各指标的分数
	var riskOnCount, riskOffCount float64
	var totalScore float64
	indicatorScores := make([]IndicatorScore, 0)

	for _, indicator := range indicators {
		// 找到对应的配置
		var config *IndicatorConfig
		for i := range CORE_INDICATORS {
			if CORE_INDICATORS[i].SeriesID == indicator.SeriesID {
				config = &CORE_INDICATORS[i]
				break
			}
		}

		if config == nil {
			continue
		}

		score, signal := calculateIndicatorScore(*config, indicator.Value)
		indicatorScores = append(indicatorScores, IndicatorScore{
			SeriesID: indicator.SeriesID,
			Name:     indicator.Name,
			Value:    indicator.Value,
			Score:    score,
			Signal:   signal,
		})

		totalScore += score
		if signal == "risk_on" {
			riskOnCount++
		} else {
			riskOffCount++
		}
	}

	// 计算综合分数
	avgScore := totalScore / float64(len(indicatorScores))
	riskOnScore := riskOnCount / float64(len(indicatorScores)) * 100
	riskOffScore := riskOffCount / float64(len(indicatorScores)) * 100

	// 确定情绪类型
	sentimentType := "neutral"
	if avgScore > 20 {
		sentimentType = "risk_on"
	} else if avgScore < -20 {
		sentimentType = "risk_off"
	}

	// 计算置信度 (0-100)
	confidence := 50 + (avgScore / 2)
	if confidence < 0 {
		confidence = 0
	} else if confidence > 100 {
		confidence = 100
	}

	// 构建详情 JSON
	details := map[string]interface{}{
		"indicator_scores": indicatorScores,
		"avg_score":        avgScore,
	}
	detailsJSON, _ := json.Marshal(details)

	// 存储到数据库
	today := time.Now().Format("2006-01-02")
	query := `
		INSERT INTO sentiment_index (sentiment_date, risk_on_score, risk_off_score, confidence, sentiment_type, details)
		VALUES (?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			risk_on_score = VALUES(risk_on_score),
			risk_off_score = VALUES(risk_off_score),
			confidence = VALUES(confidence),
			sentiment_type = VALUES(sentiment_type),
			details = VALUES(details),
			updated_at = NOW()
	`

	_, err = db.Exec(query, today, riskOnScore, riskOffScore, confidence, sentimentType, string(detailsJSON))
	return err
}

// 获取指定日期的情绪指数
func getSentimentIndexByDate(db *sqlx.DB, date string) (*SentimentResult, error) {
	var row struct {
		RiskOnScore  float64 `db:"risk_on_score"`
		RiskOffScore float64 `db:"risk_off_score"`
		Confidence   float64 `db:"confidence"`
		SentimentType string  `db:"sentiment_type"`
		Details      string  `db:"details"`
	}

	err := db.Get(&row, `
		SELECT risk_on_score, risk_off_score, confidence, sentiment_type, details
		FROM sentiment_index
		WHERE sentiment_date = ?
	`, date)

	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	var details map[string]interface{}
	json.Unmarshal([]byte(row.Details), &details)

	var indicatorScores []IndicatorScore
	if scores, ok := details["indicator_scores"].([]interface{}); ok {
		for _, s := range scores {
			if scoreMap, ok := s.(map[string]interface{}); ok {
				indicatorScores = append(indicatorScores, IndicatorScore{
					SeriesID: scoreMap["series_id"].(string),
					Name:     scoreMap["name"].(string),
					Value:    scoreMap["value"].(float64),
					Score:    scoreMap["score"].(float64),
					Signal:   scoreMap["signal"].(string),
				})
			}
		}
	}

	overallScore := row.RiskOnScore - row.RiskOffScore

	return &SentimentResult{
		Date:            date,
		RiskOnScore:     row.RiskOnScore,
		RiskOffScore:    row.RiskOffScore,
		OverallScore:    overallScore,
		Confidence:      row.Confidence,
		SentimentType:   row.SentimentType,
		IndicatorScores: indicatorScores,
	}, nil
}

// 获取情绪指数历史
func getSentimentIndexHistory(db *sqlx.DB, days int) ([]SentimentResult, error) {
	var rows []struct {
		SentimentDate string  `db:"sentiment_date"`
		RiskOnScore   float64 `db:"risk_on_score"`
		RiskOffScore  float64 `db:"risk_off_score"`
		Confidence    float64 `db:"confidence"`
		SentimentType string  `db:"sentiment_type"`
		Details       string  `db:"details"`
	}

	err := db.Select(&rows, `
		SELECT sentiment_date, risk_on_score, risk_off_score, confidence, sentiment_type, details
		FROM sentiment_index
		WHERE sentiment_date >= DATE_SUB(CURDATE(), INTERVAL ? DAY)
		ORDER BY sentiment_date ASC
	`, days)

	if err != nil {
		return nil, err
	}

	var results []SentimentResult
	for _, row := range rows {
		var details map[string]interface{}
		json.Unmarshal([]byte(row.Details), &details)

		var indicatorScores []IndicatorScore
		if scores, ok := details["indicator_scores"].([]interface{}); ok {
			for _, s := range scores {
				if scoreMap, ok := s.(map[string]interface{}); ok {
					indicatorScores = append(indicatorScores, IndicatorScore{
						SeriesID: scoreMap["series_id"].(string),
						Name:     scoreMap["name"].(string),
						Value:    scoreMap["value"].(float64),
						Score:    scoreMap["score"].(float64),
						Signal:   scoreMap["signal"].(string),
					})
				}
			}
		}

		overallScore := row.RiskOnScore - row.RiskOffScore

		results = append(results, SentimentResult{
			Date:            row.SentimentDate,
			RiskOnScore:     row.RiskOnScore,
			RiskOffScore:    row.RiskOffScore,
			OverallScore:    overallScore,
			Confidence:      row.Confidence,
			SentimentType:   row.SentimentType,
			IndicatorScores: indicatorScores,
		})
	}

	return results, nil
}
