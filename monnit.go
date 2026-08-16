package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"
)

const DATE_FORMAT = "Mon, 02 Jan 2006 15:04:05"
const CACHE_FILE = "monnit.json"

// INITIAL_LOOKBACK is how far back we request data when there is no prior
// update to base an incremental request on (e.g. first run, empty cache).
const INITIAL_LOOKBACK = 7 * 24 * time.Hour

// MIN_LOOKBACK is the shortest span we'll ever request, even if the last
// update was more recent than this (e.g. a shorter refresh interval).
const MIN_LOOKBACK = 30 * time.Minute

type Monnit struct {
	sync.RWMutex
	sensorId     string
	apiKeyId     string
	apiSecretKey string
	apiUrl       string
	lastData     *SensorDataMessages
}

func NewMonnit(sensorID, apiKeyID, apiSecretKey, url string, interval time.Duration) *Monnit {
	monnit := Monnit{
		sensorId:     sensorID,
		apiKeyId:     apiKeyID,
		apiSecretKey: apiSecretKey,
		apiUrl:       url,
	}

	// Load cached data
	if f, err := os.Open(CACHE_FILE); err == nil {
		if err = json.NewDecoder(f).Decode(&monnit.lastData); err != nil {
			slog.Error("unable to restore cached values", "error", err)
		}
		slog.Info("loaded cached Monnit data", "cache", CACHE_FILE)
		slog.Info("latest reading", "measurement", monnit.LastReading())
	} else {
		slog.Info("cached Monnit data not found", "cache", CACHE_FILE)
		if err = monnit.LoadData(); err != nil {
			slog.Warn("problem loading data on startup", "error", err)
		}
		slog.Info("latest reading", "measurement", monnit.LastReading())
	}

	go monnit.refresh(interval)

	return &monnit
}

// refresh automatically updates sensor data at the interval
func (m *Monnit) refresh(interval time.Duration) {
	ticker := time.NewTicker(interval)
	for range ticker.C {
		err := m.LoadData()
		if err != nil {
			slog.Error("failed to load data", "error", err)
		}
		slog.Debug("refreshed data", "interval", interval)
		slog.Info("latest reading", "measurement", m.LastReading())
	}
}

func (m *Monnit) LoadData() error {
	m.Lock()
	defer m.Unlock()

	// Request from the last successful update onwards, falling back to
	// INITIAL_LOOKBACK when we have no prior update to work from.
	toDate := time.Now().UTC()
	fromDate := toDate.Add(-INITIAL_LOOKBACK).UTC()
	if m.lastData != nil && !m.lastData.LastUpdated.IsZero() {
		fromDate = m.lastData.LastUpdated.UTC()
	}
	if maxFromDate := toDate.Add(-MIN_LOOKBACK); fromDate.After(maxFromDate) {
		fromDate = maxFromDate
	}

	slog.Debug("polling sensor", "last", fromDate, "current", toDate, "delta", toDate.Sub(fromDate))

	sdm := SensorDataMessages{
		LastUpdated: toDate,
	}

	req, err := http.NewRequest("GET", m.apiUrl, nil)
	if err != nil {
		slog.Error("error creating request", "error", err)
		return err
	}

	// Set API keys in HTTP headers
	req.Header.Set("APIKeyID", m.apiKeyId)
	req.Header.Set("APISecretKey", m.apiSecretKey)

	// Pass sensor ID and date range as query params
	q := req.URL.Query()
	q.Add("sensorID", m.sensorId)
	q.Add("fromDate", fromDate.Format(DATE_FORMAT))
	q.Add("toDate", toDate.Format(DATE_FORMAT))
	req.URL.RawQuery = q.Encode()

	slog.Debug("loading data from Monnit API", "url", req.URL.String(),
		"fromDate", fromDate.Format(DATE_FORMAT),
		"toDate", toDate.Format(DATE_FORMAT),
	)

	// Make request
	client := &http.Client{}
	res, err := client.Do(req)
	if err != nil {
		slog.Error("error sending request", "error", err)
		return err
	}
	defer res.Body.Close()

	// Parse response
	body, err := io.ReadAll(res.Body)
	if err != nil {
		slog.Error("error reading response body", "error", err)
		return err
	}
	if err = json.Unmarshal(body, &sdm); err != nil {
		slog.Error("error decoding JSON response", "error", err)
		return err
	}

	// Ignore empty results: keep the previous reading and cache, and leave
	// LastUpdated as-is so the next poll retries from the same point.
	if len(sdm.Messages) == 0 {
		slog.Debug("no readings returned, ignoring result", "fromDate", fromDate, "toDate", toDate)
		return nil
	}

	// Update cache and data
	if err = os.WriteFile(CACHE_FILE, body, 0644); err != nil {
		slog.Error("error writing cache file", "error", err)
	}
	m.lastData = &sdm

	return nil
}

func (m *Monnit) LastReading() *SensorDataMessage {
	m.RLock()
	defer m.RUnlock()

	if m.lastData == nil {
		return &SensorDataMessage{}
	}
	return m.lastData.GetLast()
}

// ToApiResponse converts the Monnit's last sensor data messages to an ApiResponse format containing API messages.
func (m *Monnit) ToApiResponse() ApiResponse {
	m.RLock()
	defer m.RUnlock()

	var apiMessages []ApiMessage
	for _, m := range m.lastData.Messages {
		apiMessages = append(apiMessages, m.ToApiMessage())
	}
	return apiMessages
}

// SensorDataMessages represents the structure for sensor data communication.
// It contains the method used and a slice of SensorDataMessage structs.
type SensorDataMessages struct {
	Method      string              `json:"Method"`
	Messages    []SensorDataMessage `json:"Result"`
	LastUpdated time.Time
}

func (sdm *SensorDataMessages) GetLast() *SensorDataMessage {
	if len(sdm.Messages) == 0 {
		return &SensorDataMessage{}
	}
	return &sdm.Messages[0]
}

type SensorDataMessage struct {
	DataMessageGUID             string      `json:"DataMessageGUID"`
	SensorID                    int         `json:"SensorID"`
	MessageDate                 MessageDate `json:"MessageDate"`
	State                       int         `json:"State"`
	SignalStrength              int         `json:"SignalStrength"`
	Voltage                     float64     `json:"Voltage"`
	Battery                     int         `json:"Battery"`
	Data                        string      `json:"Data"`
	DisplayData                 string      `json:"DisplayData"`
	Temperature                 Temperature `json:"PlotValue"`
	MetNotificationRequirements bool        `json:"MetNotificationRequirements"`
	GatewayID                   int         `json:"GatewayID"`
	DataValues                  string      `json:"DataValues"`
	DataTypes                   string      `json:"DataTypes"`
	PlotValues                  string      `json:"PlotValues"`
	PlotLabels                  string      `json:"PlotLabels"`
}

func (m SensorDataMessage) LogValue() slog.Value {
	return slog.GroupValue(
		slog.Time("date", time.Time(m.MessageDate)),
		slog.String("temperature", m.Temperature.String()),
		slog.Int("signal_strength", m.SignalStrength),
	)
}

// ToApiMessage converts a SensorDataMessage to an ApiMessage, mapping relevant fields such as temperature and date.
func (m *SensorDataMessage) ToApiMessage() ApiMessage {
	return ApiMessage{
		Temperature:  m.Temperature,
		LastModified: m.MessageDate,
	}
}
