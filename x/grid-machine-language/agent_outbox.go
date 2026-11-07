package gridmachine

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// AgentOutbox retains deliveries until their receiver returns a matching
// durable acknowledgement. A crash after the remote acknowledgement but
// before the local move simply causes a safe duplicate retry.
type AgentOutbox struct {
	root     string
	pending  string
	sent     string
	receipts string
	mu       sync.Mutex
}

// OpenAgentOutbox opens one explicit durable sender queue.
func OpenAgentOutbox(path string) (*AgentOutbox, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("outbox path is required")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	outbox := &AgentOutbox{
		root: abs, pending: filepath.Join(abs, "pending"), sent: filepath.Join(abs, "sent"),
		receipts: filepath.Join(abs, "receipts"),
	}
	for _, directory := range []string{outbox.root, outbox.pending, outbox.sent, outbox.receipts} {
		if err := os.MkdirAll(directory, 0o700); err != nil {
			return nil, err
		}
	}
	return outbox, nil
}

// Queue writes a delivery durably before any connection attempt.
func (outbox *AgentOutbox) Queue(delivery AgentDelivery) (string, error) {
	if outbox == nil {
		return "", fmt.Errorf("outbox is required")
	}
	delivery, data, err := normalizeAgentDelivery(delivery)
	if err != nil {
		return "", err
	}
	outbox.mu.Lock()
	defer outbox.mu.Unlock()
	if _, err := os.Stat(filepath.Join(outbox.sent, delivery.ID+".json")); err == nil {
		return delivery.ID, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	_, err = writeAgentFileOnce(filepath.Join(outbox.pending, delivery.ID+".json"), data)
	return delivery.ID, err
}

// Send transmits one pending delivery and moves it to sent only after a
// matching acknowledgement has been durably recorded.
func (outbox *AgentOutbox) Send(ctx context.Context, id, address string) (AgentDeliveryResponse, error) {
	if outbox == nil || !validAgentDeliveryID(id) {
		return AgentDeliveryResponse{}, fmt.Errorf("outbox and delivery ID are required")
	}
	outbox.mu.Lock()
	defer outbox.mu.Unlock()
	pendingPath := filepath.Join(outbox.pending, id+".json")
	sentPath := filepath.Join(outbox.sent, id+".json")
	data, err := os.ReadFile(pendingPath)
	if errors.Is(err, os.ErrNotExist) {
		receipt, receiptErr := os.ReadFile(filepath.Join(outbox.receipts, id+".json"))
		if receiptErr != nil {
			return AgentDeliveryResponse{}, receiptErr
		}
		return decodeAgentResponse(receipt)
	}
	if err != nil {
		return AgentDeliveryResponse{}, err
	}
	delivery, err := decodeAgentDelivery(data)
	if err != nil {
		return AgentDeliveryResponse{}, err
	}
	response, err := SendAgentDelivery(ctx, address, delivery)
	if err != nil {
		return AgentDeliveryResponse{}, err
	}
	if response.ID != id {
		return AgentDeliveryResponse{}, fmt.Errorf("acknowledgement ID %q does not match delivery %q", response.ID, id)
	}
	receipt, err := encodeAgentResponse(response)
	if err != nil {
		return AgentDeliveryResponse{}, err
	}
	if _, err := writeAgentFileOnce(filepath.Join(outbox.receipts, id+".json"), receipt); err != nil {
		return AgentDeliveryResponse{}, err
	}
	if err := os.Rename(pendingPath, sentPath); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return AgentDeliveryResponse{}, err
		}
	}
	if err := syncDirectory(outbox.pending); err != nil {
		return AgentDeliveryResponse{}, err
	}
	if err := syncDirectory(outbox.sent); err != nil {
		return AgentDeliveryResponse{}, err
	}
	return response, nil
}

func validAgentDeliveryID(id string) bool {
	decoded, err := hex.DecodeString(id)
	return err == nil && len(decoded) == 32 && len(id) == 64
}

// Pending returns delivery IDs that have not yet received an acknowledgement.
func (outbox *AgentOutbox) Pending() ([]string, error) {
	if outbox == nil {
		return nil, fmt.Errorf("outbox is required")
	}
	entries, err := os.ReadDir(outbox.pending)
	if err != nil {
		return nil, err
	}
	result := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") {
			result = append(result, strings.TrimSuffix(entry.Name(), ".json"))
		}
	}
	sort.Strings(result)
	return result, nil
}

// SendAgentDelivery performs one socket attempt. Retry policy belongs to the
// durable outbox or its caller; the receiver makes repeated attempts safe.
func SendAgentDelivery(ctx context.Context, address string, delivery AgentDelivery) (AgentDeliveryResponse, error) {
	delivery, data, err := normalizeAgentDelivery(delivery)
	if err != nil {
		return AgentDeliveryResponse{}, err
	}
	if strings.TrimSpace(address) == "" {
		return AgentDeliveryResponse{}, fmt.Errorf("agent address is required")
	}
	connection, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return AgentDeliveryResponse{}, err
	}
	defer func() {
		if err := connection.Close(); err != nil {
			// The durable outbox owns retries. A close failure after an attempted
			// exchange is diagnostic and must not be silently discarded.
			log.Printf("close outbound agent connection: %v", err)
		}
	}()
	deadline := time.Now().Add(2 * time.Minute)
	if value, ok := ctx.Deadline(); ok {
		deadline = value
	}
	if err := connection.SetDeadline(deadline); err != nil {
		return AgentDeliveryResponse{}, fmt.Errorf("set outbound agent deadline: %w", err)
	}
	if _, err := io.Copy(connection, bytes.NewReader(data)); err != nil {
		return AgentDeliveryResponse{}, err
	}
	if tcp, ok := connection.(*net.TCPConn); ok {
		if err := tcp.CloseWrite(); err != nil {
			return AgentDeliveryResponse{}, err
		}
	}
	responseData, err := io.ReadAll(io.LimitReader(connection, maxAgentNetworkMessageBytes+1))
	if err != nil {
		return AgentDeliveryResponse{}, err
	}
	if len(responseData) > maxAgentNetworkMessageBytes {
		return AgentDeliveryResponse{}, fmt.Errorf("agent response exceeds network message bound")
	}
	response, err := decodeAgentResponse(responseData)
	if err != nil {
		return AgentDeliveryResponse{}, err
	}
	if response.ID != delivery.ID {
		return AgentDeliveryResponse{}, fmt.Errorf("agent response ID does not match delivery")
	}
	return response, nil
}
