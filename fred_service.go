package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"time"

	"github.com/jmoiron/sqlx"
)

const FRED_BASE_URL = "https://api.stlouisfed.org/fred/series/observations"

// FRED 观测数据
type FREDObservation struct {
	Date  string `json:"date"`
	Value string `json:"value"`
}

// FRED API 响应
type FREDResponse struct {
	Observations []FREDObservation `json:"observations"`
}

// 指标配置
type IndicatorConfig struct {
	SeriesID        string
	Name            string
	Description     string
	RiskOnThreshold  float64
	RiskOffThreshold float64
}

var CORE_INDICATORS = []IndicatorConfig{
	{
		SeriesID:         "VIXCLS",
		Name:             "CBOE 波动率指数 (VIX)",
		Description:      "市场恐慌指数。Risk-Off: VIX 飙升 (>20); Risk-On: VIX 低位 (<15)",
		RiskOnThreshold:  15,
		RiskOffThreshold: 20,
	},
	{
		SeriesID:         "BAMLH0A0HYM2",
		Name:             "ICE 美银高收益债利差",
		Description:      "高收益债利差。Risk-Off: 利差扩大; Risk-On: 利差收窄",
		RiskOnThreshold:  350,
		RiskOffThreshold: 500,
	},
	{
		SeriesID:         "BAA10Y",
		Name:             "Moody's Baa 级公司债与国债利差",
		Description:      "中等信用债与国债利差。Risk-Off: 利差扩大; Risk-On: 利差收窄",
		RiskOnThreshold:  150,
		RiskOffThreshold: 250,
	},
	{
		SeriesID:         "DEXJPUS",
		Name:             "日元兑美元汇率",
		Description:      "日元汇率。Risk-Off: 日元升值 (数值下降); Risk-On: 日元贬值 (数值上升)",
		RiskOnThreshold:  110,
		RiskOffThreshold: 100,
	},
	{
		SeriesID:         "MMNRNJ",
		Name:             "美国黄金储备 (百万美元)",
		Description:      "美国黄金储备价值。Risk-Off: 金价上涨; Risk-On: 金价下跌",
		RiskOnThreshold:  150000,
		RiskOffThreshold: 160000,
	},
	{
		SeriesID:         "SP500",
		Name:             "标普500指数",
		Description:      "标普500指数。Risk-On: 股市上涨; Risk-Off: 股市下跌",
		RiskOnThreshold:  4000,
		RiskOffThreshold: 3500,
	},
	{
		SeriesID:         "T10Y2Y",
		Name:             "10年期-2年期美债利差",
		Description:      "10年期-2年期美债利差。Risk-Off: 曲线倒挂 (利差为负); Risk-On: 曲线陡峭化 (利差扩大)",
		RiskOnThreshold:  0.5,
		RiskOffThreshold: -0.1,
	},
	{
		SeriesID:         "DTWEXBGS",
		Name:             "贸易加权美元指数",
		Description:      "贸易加权美元指数。Risk-Off: 美元走强; Risk-On: 美元走弱",
		RiskOnThreshold:  105,
		RiskOffThreshold: 110,
	},
}

// 从 FRED API 获取指标数据
func fetchIndicatorFromFRED(seriesID string, apiKey string) (*FREDResponse, error) {
	params := url.Values{}
	params.Add("series_id", seriesID)
	params.Add("api_key", apiKey)
	params.Add("file_type", "json")
	params.Add("observation_start", "2020-01-01")
	params.Add("limit", "500")

	fullURL := fmt.Sprintf("%s?%s", FRED_BASE_URL, params.Encode())

	resp, err := http.Get(fullURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("FRED API error: %d - %s", resp.StatusCode, string(body))
	}

	var data FREDResponse
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}

	return &data, nil
}

// 存储指标数据到数据库
func storeIndicatorData(db *sqlx.DB, seriesID string, config IndicatorConfig, observations []FREDObservation) error {
	if len(observations) == 0 {
		return nil
	}

	// 获取最新和前一个值
	var currentValue, previousValue *float64
	for i := len(observations) - 1; i >= 0; i-- {
		val, err := strconv.ParseFloat(observations[i].Value, 64)
		if err != nil || observations[i].Value == "." {
			continue
		}
		if currentValue == nil {
			currentValue = &val
		} else if previousValue == nil {
			previousValue = &val
			break
		}
	}

	var changePercent *float64
	if currentValue != nil && previousValue != nil {
		cp := ((*currentValue - *previousValue) / *previousValue) * 100
		changePercent = &cp
	}

	// 更新或插入指标
	query := `
		INSERT INTO fred_indicators (series_id, name, description, current_value, previous_value, change_percent, last_updated)
		VALUES (?, ?, ?, ?, ?, ?, NOW())
		ON DUPLICATE KEY UPDATE
			current_value = VALUES(current_value),
			previous_value = VALUES(previous_value),
			change_percent = VALUES(change_percent),
			last_updated = NOW()
	`

	_, err := db.Exec(query, seriesID, config.Name, config.Description, currentValue, previousValue, changePercent)
	if err != nil {
		return err
	}

	// 存储历史观测数据
	for _, obs := range observations {
		val, err := strconv.ParseFloat(obs.Value, 64)
		if err != nil || obs.Value == "." {
			continue
		}

		obsDate, err := time.Parse("2006-01-02", obs.Date)
		if err != nil {
			continue
		}

		_, err = db.Exec(`
			INSERT INTO fred_observations (series_id, observation_date, value)
			VALUES (?, ?, ?)
			ON DUPLICATE KEY UPDATE value = VALUES(value)
		`, seriesID, obsDate, val)
		if err != nil {
			return err
		}
	}

	return nil
}

// 启动定时数据收集任务
func startDataCollectionScheduler(db *sqlx.DB) {
	apiKey := os.Getenv("FRED_API_KEY")
	if apiKey == "" {
		fmt.Println("Warning: FRED_API_KEY not set, data collection disabled")
		return
	}

	// 初始立即执行一次
	collectFREDData(db, apiKey)

	// 每小时执行一次
	ticker := time.NewTicker(1 * time.Hour)
	defer ticker.Stop()

	for range ticker.C {
		collectFREDData(db, apiKey)
	}
}

// 收集 FRED 数据
func collectFREDData(db *sqlx.DB, apiKey string) {
	fmt.Println("Starting FRED data collection...")
	for _, indicator := range CORE_INDICATORS {
		data, err := fetchIndicatorFromFRED(indicator.SeriesID, apiKey)
		if err != nil {
			fmt.Printf("Error fetching %s: %v\n", indicator.SeriesID, err)
			continue
		}

		if err := storeIndicatorData(db, indicator.SeriesID, indicator, data.Observations); err != nil {
			fmt.Printf("Error storing %s: %v\n", indicator.SeriesID, err)
			continue
		}

		fmt.Printf("Successfully updated %s\n", indicator.SeriesID)
	}

	// 更新市场情绪指数
	if err := calculateAndStoreSentimentIndex(db); err != nil {
		fmt.Printf("Error calculating sentiment index: %v\n", err)
	}

	fmt.Println("FRED data collection completed")
}
