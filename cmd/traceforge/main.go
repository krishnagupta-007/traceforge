package main

import (
	"context"
	"database/sql"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/krishnagupta-007/traceforge/internal/httpapi"
	"github.com/krishnagupta-007/traceforge/internal/store"
)

func main() {
	dsn := env("DATABASE_URL", "postgres://traceforge:traceforge@localhost:5432/traceforge?sslmode=disable")
	db, err := sql.Open("pgx", dsn)
	if err != nil { log.Fatal(err) }
	defer db.Close()
	db.SetMaxOpenConns(15)
	db.SetMaxIdleConns(5)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil { log.Fatalf("database connection: %v", err) }
	migration, err := os.ReadFile("migrations/001_init.sql")
	if err != nil { log.Fatalf("read migration: %v", err) }
	if _, err := db.ExecContext(ctx, string(migration)); err != nil { log.Fatalf("migrate database: %v", err) }

	server := &http.Server{
		Addr: ":" + env("PORT", "8080"),
		Handler: httpapi.New(store.NewPostgres(db)).Routes(),
		ReadHeaderTimeout: 5*time.Second, ReadTimeout: 10*time.Second,
		WriteTimeout: 15*time.Second, IdleTimeout: 60*time.Second,
	}
	go func() {
		log.Printf("TraceForge listening on %s", server.Addr)
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed { log.Fatalf("server: %v", err) }
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	shutdown, done := context.WithTimeout(context.Background(), 10*time.Second)
	defer done()
	if err := server.Shutdown(shutdown); err != nil { log.Printf("shutdown: %v", err) }
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" { return value }
	return fallback
}
