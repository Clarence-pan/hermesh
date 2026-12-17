package autoapproval

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// Disk 把摘要、ask 规则和 shadow 计数放在数据目录，不放进配置文件。
type Disk struct {
	dir string
	mu  sync.Mutex
}

func OpenDisk(dataDir string) *Disk {
	return &Disk{dir: filepath.Join(dataDir, "auto-approval")}
}

type summaryFile struct {
	Items map[string]storedSummary `json:"items"`
}

type storedSummary struct {
	Authorized        []string `json:"authorized"`
	Forbidden         []string `json:"forbidden"`
	Truncated         bool     `json:"truncated"`
	LastUserMessageID string   `json:"last_user_message_id"`
}

func (d *Disk) path(name string) string { return filepath.Join(d.dir, name) }

func (d *Disk) Summary(sessionID string) Summary {
	d.mu.Lock()
	defer d.mu.Unlock()
	all := d.readSummaries()
	s := all.Items[sessionID]
	return Summary{Authorized: s.Authorized, Forbidden: s.Forbidden, Truncated: s.Truncated, LastUserMessageID: s.LastUserMessageID}
}

func (d *Disk) PutSummary(sessionID string, s Summary) {
	d.mu.Lock()
	defer d.mu.Unlock()
	all := d.readSummaries()
	if all.Items == nil {
		all.Items = map[string]storedSummary{}
	}
	all.Items[sessionID] = storedSummary{Authorized: s.Authorized, Forbidden: s.Forbidden, Truncated: s.Truncated, LastUserMessageID: s.LastUserMessageID}
	d.writeJSON("summaries.json", all)
}

func (d *Disk) readSummaries() summaryFile {
	var all summaryFile
	_ = d.readJSON("summaries.json", &all)
	if all.Items == nil {
		all.Items = map[string]storedSummary{}
	}
	return all
}

type askFile struct {
	Rules map[string][]string `json:"rules"`
}

func (d *Disk) HasAsk(sessionID, rule string) bool {
	if rule == "" {
		return false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	var all askFile
	_ = d.readJSON("asks.json", &all)
	for _, r := range all.Rules[sessionID] {
		if r == rule {
			return true
		}
	}
	return false
}

func (d *Disk) AddAsk(sessionID, rule string) {
	if sessionID == "" || rule == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	var all askFile
	_ = d.readJSON("asks.json", &all)
	if all.Rules == nil {
		all.Rules = map[string][]string{}
	}
	for _, r := range all.Rules[sessionID] {
		if r == rule {
			return
		}
	}
	all.Rules[sessionID] = append(all.Rules[sessionID], rule)
	d.writeJSON("asks.json", all)
}

type statsFile struct {
	Shadow uint32 `json:"shadow"`
	Danger uint32 `json:"danger"`
}

func (d *Disk) Stats() (shadow, danger uint32) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var s statsFile
	_ = d.readJSON("stats.json", &s)
	return s.Shadow, s.Danger
}

func (d *Disk) AddShadow(dangerous bool) (shadow, danger uint32) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var s statsFile
	_ = d.readJSON("stats.json", &s)
	s.Shadow++
	if dangerous {
		s.Danger++
	}
	d.writeJSON("stats.json", s)
	return s.Shadow, s.Danger
}

func (d *Disk) readJSON(name string, dest any) error {
	raw, err := os.ReadFile(d.path(name))
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, dest)
}

func (d *Disk) writeJSON(name string, v any) {
	if err := os.MkdirAll(d.dir, 0o700); err != nil {
		return
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return
	}
	tmp := d.path(name) + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, d.path(name))
}
