package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"obvizard/internal/agent"
)

// The session logs only move when Codex runs on this computer, while the plan's
// limits are shared with other OpenAI tools. LiveUsage asks Codex itself for
// the current limits, through the app server the Codex apps use: it starts
// `codex app-server`, sends `account/rateLimits/read` and stops it. This is
// a read of the signed-in account's usage; it runs no model and reads no code.

// liveUsageTimeout bounds the whole exchange, start-up included.
const liveUsageTimeout = 15 * time.Second

type rpcMessage struct {
	ID     *int            `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type liveLimits struct {
	RateLimits *struct {
		Primary   *liveWindow `json:"primary"`
		Secondary *liveWindow `json:"secondary"`
		Reached   *string     `json:"rateLimitReachedType"`
	} `json:"rateLimits"`
}

type liveWindow struct {
	UsedPercent        *float64 `json:"usedPercent"`
	WindowDurationMins int      `json:"windowDurationMins"`
	ResetsAt           int64    `json:"resetsAt"`
}

func (window *liveWindow) logged() *rateWindow {
	if window == nil {
		return nil
	}
	return &rateWindow{UsedPercent: window.UsedPercent, WindowMinutes: window.WindowDurationMins, ResetsAt: window.ResetsAt}
}

// LiveUsage returns the account's current rate limits as Codex reports them.
func (c Codex) LiveUsage(ctx context.Context) (agent.Usage, error) {
	ctx, cancel := context.WithTimeout(ctx, liveUsageTimeout)
	defer cancel()
	cmd := c.command(ctx, "app-server")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return agent.Usage{}, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return agent.Usage{}, err
	}
	if err := cmd.Start(); err != nil {
		return agent.Usage{}, err
	}
	defer func() {
		_ = stdin.Close()
		cancel()
		_ = cmd.Wait()
	}()

	requests := []any{
		map[string]any{"id": 1, "method": "initialize", "params": map[string]any{
			"clientInfo": map[string]string{"name": "obvizard", "version": "1"},
		}},
		map[string]any{"method": "initialized"},
		map[string]any{"id": 2, "method": "account/rateLimits/read"},
	}
	encoder := json.NewEncoder(stdin)
	for _, request := range requests {
		if err := encoder.Encode(request); err != nil {
			return agent.Usage{}, err
		}
	}
	return readLimits(stdout)
}

// readLimits waits for the answer to request 2 among the server's messages.
func readLimits(output io.Reader) (agent.Usage, error) {
	scanner := bufio.NewScanner(output)
	scanner.Buffer(make([]byte, 64<<10), 4<<20)
	for scanner.Scan() {
		var message rpcMessage
		if json.Unmarshal(scanner.Bytes(), &message) != nil || message.ID == nil || *message.ID != 2 {
			continue
		}
		if message.Error != nil {
			return agent.Usage{}, fmt.Errorf("Codex couldn't read the usage: %s", message.Error.Message)
		}
		var result liveLimits
		if err := json.Unmarshal(message.Result, &result); err != nil || result.RateLimits == nil {
			return agent.Usage{}, errors.New("Codex didn't report any usage.")
		}
		limits := rateLimits{
			Primary:   result.RateLimits.Primary.logged(),
			Secondary: result.RateLimits.Secondary.logged(),
			Reached:   result.RateLimits.Reached,
		}
		return limits.usage(), nil
	}
	if err := scanner.Err(); err != nil {
		return agent.Usage{}, err
	}
	return agent.Usage{}, errors.New("Codex stopped before reporting the usage.")
}
