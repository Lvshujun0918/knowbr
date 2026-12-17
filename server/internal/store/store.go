package store

import (
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"knowbr/server/internal/models"
)

// ErrNotFound 表示记录不存在。
var ErrNotFound = errors.New("学习记录不存在")

// Store 封装 GORM 数据访问。
type Store struct {
	db *gorm.DB
}

// Open 打开（或创建）SQLite 数据库并完成迁移。
func Open(path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	db, err := gorm.Open(sqlite.Open(path), &gorm.Config{Logger: logger.Default.LogMode(logger.Warn)})
	if err != nil {
		return nil, err
	}
	if err := db.AutoMigrate(&models.Session{}, &models.AgentRun{}, &models.Material{}, &models.ChatMessage{}); err != nil {
		return nil, err
	}
	return &Store{db: db}, nil
}

// DB 暴露底层连接，便于测试与扩展。
func (s *Store) DB() *gorm.DB { return s.db }

// Create 保存一条新记录。
func (s *Store) Create(m *models.Session) error { return s.db.Create(m).Error }

// Save 更新一条记录。
func (s *Store) Save(m *models.Session) error { return s.db.Save(m).Error }

// Get 按 ID 读取记录。
func (s *Store) Get(id string) (*models.Session, error) {
	var m models.Session
	err := s.db.First(&m, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// ListRecent 按创建时间倒序返回最近的学习记录，并可在 SQL 层排除指定会话。
// 智能体历史查询使用它，避免先取一批再在内存里过滤导致实际可用条数变少。
func (s *Store) ListRecent(limit int, excludeID string) ([]models.Session, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := s.db.Order("created_at DESC").Limit(limit)
	if excludeID != "" {
		q = q.Where("id <> ?", excludeID)
	}
	var list []models.Session
	if err := q.Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// List 按创建时间倒序返回最近的学习记录。
func (s *Store) List(limit int) ([]models.Session, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var list []models.Session
	if err := s.db.Order("created_at DESC").Limit(limit).Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// Delete 删除一条记录及其决策运行记录。
func (s *Store) Delete(id string) error {
	res := s.db.Delete(&models.Session{}, "id = ?", id)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	_ = s.db.Where("session_id = ?", id).Delete(&models.AgentRun{}).Error
	_ = s.db.Where("session_id = ?", id).Delete(&models.ChatMessage{}).Error
	return nil
}

// DeleteAll 清空全部记录与决策运行记录，返回删除的会话条数。
func (s *Store) DeleteAll() (int64, error) {
	res := s.db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&models.Session{})
	if res.Error != nil {
		return 0, res.Error
	}
	_ = s.db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&models.AgentRun{}).Error
	_ = s.db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&models.ChatMessage{}).Error
	return res.RowsAffected, nil
}

// CreateMaterial 保存一条新材料记录。
func (s *Store) CreateMaterial(m *models.Material) error { return s.db.Create(m).Error }

// SaveMaterial 更新一条材料记录。
func (s *Store) SaveMaterial(m *models.Material) error { return s.db.Save(m).Error }

// GetMaterial 按 ID 读取材料。
func (s *Store) GetMaterial(id string) (*models.Material, error) {
	var m models.Material
	err := s.db.First(&m, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// CreateChatMessage 保存一条对话消息。
func (s *Store) CreateChatMessage(m *models.ChatMessage) error { return s.db.Create(m).Error }

// ListChatMessages 按写入顺序返回某会话的全部对话消息。
func (s *Store) ListChatMessages(sessionID string) ([]models.ChatMessage, error) {
	var list []models.ChatMessage
	if err := s.db.Where("session_id = ?", sessionID).Order("id ASC").Find(&list).Error; err != nil {
		return nil, err
	}
	return list, nil
}

// CreateAgentRun 保存一次智能体决策运行记录。
func (s *Store) CreateAgentRun(run *models.AgentRun) error {
	return s.db.Create(run).Error
}

// ListAgentRuns 按时间倒序返回某会话（或全部会话，sessionID 为空时）的决策运行记录。
func (s *Store) ListAgentRuns(sessionID string, limit int) ([]models.AgentRun, error) {
	if limit <= 0 || limit > 500 {
		limit = 50
	}
	q := s.db.Order("created_at DESC").Limit(limit)
	if sessionID != "" {
		q = q.Where("session_id = ?", sessionID)
	}
	var runs []models.AgentRun
	if err := q.Find(&runs).Error; err != nil {
		return nil, err
	}
	return runs, nil
}

// PruneAgentRuns 只保留最近 keep 条决策运行记录，避免演示数据库无限增长。
func (s *Store) PruneAgentRuns(keep int) error {
	if keep <= 0 {
		keep = 500
	}
	var ids []string
	if err := s.db.Model(&models.AgentRun{}).Order("created_at DESC").Limit(keep).Pluck("id", &ids).Error; err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	return s.db.Where("id NOT IN ?", ids).Delete(&models.AgentRun{}).Error
}

// Count 返回记录总数。
func (s *Store) Count() (int64, error) {
	var n int64
	err := s.db.Model(&models.Session{}).Count(&n).Error
	return n, err
}

// Touch 更新记录时间戳。
func (s *Store) Touch(m *models.Session) {
	m.UpdatedAt = time.Now().UTC()
}
