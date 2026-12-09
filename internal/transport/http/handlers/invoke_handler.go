package handlers

import (
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"io"
	"lambda/internal/application"
	"lambda/internal/domain/dto"
	"lambda/internal/utils"
	"lambda/internal/utils/logger"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

type InvokeHandler struct {
	InvokeService *application.InvokeService
}

func NewInvokeHandler(invokeService *application.InvokeService) *InvokeHandler {
	h := &InvokeHandler{InvokeService: invokeService}

	return h
}
func (h *InvokeHandler) Invoke(c *gin.Context) {
	log := logger.WithContext(c.Request.Context()).With(
		zap.String(logger.F.Action, "lambda.invoke"),
		zap.String(logger.F.Domain, "lambda"),
	)
	var sreq dto.InvokeFunctionRequest

	if err := c.ShouldBindJSON(&sreq); err != nil {
		log.Warn("missing identifier in request",
			zap.String(logger.F.ErrorKind, "invalid_request"),
		)
		c.JSON(http.StatusBadRequest, gin.H{"error": "Could not bind data to handler"})
		return
	}

	sreq.FunctionId = c.Param("name")
	sreq.Logger = log
	sreq.UserId = c.GetString("userId")
	sreq.RequestId = c.GetString("requestId")
	sreq.TaskID = uuid.New().String()
	cont := c.Request.Context()

	invokeResp, err := h.InvokeService.Invoke(&cont, sreq)
	if err != nil {
		log.Warn("invoke service failed",
			zap.String(logger.F.ErrorKind, "invocation_failed"),
		)
		c.JSON(http.StatusBadGateway, gin.H{"error": "Could not invoke function: " + err.Error()})
		return
	}

	utils.RespondSucces(c, http.StatusOK, "function invoked successfully", invokeResp)
}

func (h *InvokeHandler) IngestRuntimeMetrics(c *gin.Context) {
	wantKey := h.InvokeService.InvokeCfg.InvokeApiKey
	if wantKey == "" || !secureEqual(c.GetHeader("X-Api-Key"), wantKey) {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64*1024)
	var req dto.RuntimeStatusMetricsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) || errors.Is(err, io.ErrUnexpectedEOF) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "invalid or oversized metrics payload"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid metrics payload"})
		return
	}

	if err := h.InvokeService.IngestRuntimeMetrics(c.Request.Context(), c.Param("functionID"), req); err != nil {
		log := logger.WithContext(c.Request.Context())
		log.Error("failed to ingest Lambda runtime metrics",
			zap.String("function_id", c.Param("functionID")),
			zap.Error(err),
		)
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "could not persist runtime metrics"})
		return
	}

	c.JSON(http.StatusAccepted, gin.H{"status": "accepted"})
}

func secureEqual(provided, expected string) bool {
	providedHash := sha256.Sum256([]byte(provided))
	expectedHash := sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(providedHash[:], expectedHash[:]) == 1
}
