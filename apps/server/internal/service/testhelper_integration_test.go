//go:build integration

package service_test

import (
	"testing"

	"gorm.io/gorm"

	"github.com/wcpe/Beacon/apps/server/internal/testsupport"
)

// testDB 连接 service 包独立测试库并清表；未设 BEACON_TEST_DSN 则跳过。
func testDB(t *testing.T) *gorm.DB {
	return testsupport.OpenTestDB(t, "service")
}
