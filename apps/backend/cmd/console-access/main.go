// console-access is an explicit operator command, never an HTTP or startup hook.
package main

import (
	"context"
	"flag"
	"fmt"
	"gateai_aicp/apps/backend/internal/console"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
)

func main() {
	user := flag.String("user", "", "existing user UUID")
	recovery := flag.Bool("recover", false, "recover only when no effective administrators remain")
	reason := flag.String("reason", "", "mandatory recovery explanation")
	flag.Parse()
	dsn := os.Getenv("CONSOLE_DATABASE_DSN")
	if dsn == "" || *user == "" {
		fmt.Fprintln(os.Stderr, "CONSOLE_DATABASE_DSN and --user are required")
		os.Exit(1)
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		fmt.Fprintln(os.Stderr, "database connection failed")
		os.Exit(1)
	}
	raw, _ := db.DB()
	defer raw.Close()
	member, err := (&console.Store{DB: db}).Bootstrap(context.Background(), *user, *recovery, *reason)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("Console administrator ready: %s (version %d)\n", member.User.ID, member.Version)
}
