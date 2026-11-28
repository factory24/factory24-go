package idempotency

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ProcessedEvent records one handled event key; embed its table in the service migration list.
type ProcessedEvent struct {
	Key        string `gorm:"primaryKey"`
	BusinessID string `gorm:"index;not null"`
	CreatedAt  time.Time
}

func (ProcessedEvent) TableName() string { return "processed_events" }

// Claim records key once and reports whether this call was the first.
func Claim(db *gorm.DB, key, business string) (bool, error) {
	res := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&ProcessedEvent{Key: key, BusinessID: business})
	return res.RowsAffected == 1, res.Error
}

// Once runs fn in a transaction only for the first delivery of key. A replay is a no-op, and a failed fn
// rolls the claim back so the redelivery runs again. At most half the pool is held by Once transactions,
// so a handler that queries through its own *gorm.DB instead of tx still finds a free connection.
func Once(db *gorm.DB, key, business string, fn func(tx *gorm.DB) error) error {
	release := acquire(db)
	defer release()
	return db.Transaction(func(tx *gorm.DB) error {
		first, err := Claim(tx, key, business)
		if err != nil || !first {
			return err
		}
		return fn(tx)
	})
}

var (
	slotsMu sync.Mutex
	slots   = map[*sql.DB]chan struct{}{}
)

func acquire(db *gorm.DB) func() {
	sqlDB, err := db.DB()
	if err != nil {
		return func() {}
	}
	limit := sqlDB.Stats().MaxOpenConnections
	if limit == 0 {
		return func() {}
	}
	slotsMu.Lock()
	ch, ok := slots[sqlDB]
	if !ok {
		ch = make(chan struct{}, max(1, limit/2))
		slots[sqlDB] = ch
	}
	slotsMu.Unlock()
	ch <- struct{}{}
	return func() { <-ch }
}

// EventKey derives a stable key from an event header, for events that carry no id of their own.
func EventKey(topic, eventType string, timestamp int64, payload []byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s|%d|", topic, eventType, timestamp)
	h.Write(payload)
	return eventType + ":" + hex.EncodeToString(h.Sum(nil))[:32]
}
