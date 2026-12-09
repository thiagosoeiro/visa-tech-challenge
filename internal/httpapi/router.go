// Package httpapi is the HTTP transport of the ledger: it decodes requests,
// calls the ledger use cases and renders resources or RFC 9457 problems.
package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/thiagosoeiro/visa-tech-challenge/internal/ledger"
)

// Ledger is what the handlers need from the ledger use cases.
type Ledger interface {
	CreateAccount(ctx context.Context, documentNumber string) (ledger.Account, error)
	GetAccount(ctx context.Context, id int64) (ledger.Account, error)
	CreateTransaction(ctx context.Context, cmd ledger.CreateTransactionCommand, key *ledger.IdempotencyKey) (
		ledger.CreateTransactionResult, error)
}

type handler struct {
	ledger Ledger
	logger *slog.Logger
}

// NewRouter returns the HTTP handler serving the ledger API, logging each
// request and every unexpected error to logger.
func NewRouter(service Ledger, logger *slog.Logger) http.Handler {
	h := handler{ledger: service, logger: logger}

	// Gin's debug mode writes plain-text banners into the JSON log stream;
	// GIN_MODE still selects another mode explicitly.
	if os.Getenv(gin.EnvGinMode) == "" {
		gin.SetMode(gin.ReleaseMode)
	}
	router := gin.New()
	router.Use(h.logRequests, gin.CustomRecoveryWithWriter(nil, h.recoverPanic))
	router.NoRoute(func(c *gin.Context) {
		writeProblem(c, http.StatusNotFound, "no route matches "+c.Request.Method+" "+c.Request.URL.Path)
	})

	router.POST("/accounts", h.createAccount)
	router.GET("/accounts/:accountId", h.getAccount)
	router.POST("/transactions", h.createTransaction)
	return router
}

// logRequests logs one line per request once it has been served.
func (h handler) logRequests(c *gin.Context) {
	start := time.Now()
	c.Next()
	h.logger.LogAttrs(c.Request.Context(), slog.LevelInfo, "request",
		slog.String("method", c.Request.Method),
		slog.String("path", c.Request.URL.Path),
		slog.String("route", c.FullPath()),
		slog.Int("status", c.Writer.Status()),
		slog.Duration("duration", time.Since(start)),
	)
}

// recoverPanic turns a panic in a handler into a logged 500 problem, so one
// faulty request never takes the server down.
func (h handler) recoverPanic(c *gin.Context, recovered any) {
	h.logger.ErrorContext(c.Request.Context(), "panic serving request",
		slog.Any("panic", recovered), slog.String("path", c.Request.URL.Path))
	writeProblem(c, http.StatusInternalServerError, unexpectedErrorDetail)
}
