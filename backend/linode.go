package main

import (
	"container/list"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"
)

const linodeInstances = "/linode/instances"

func linodePlan() string {
	return env("LINODE_PLAN", "g6-nanode-1")
}

type linodeRateLimitError struct{ until time.Time }

func (e *linodeRateLimitError) Error() string { return "Linode API: HTTP 429" }

func linodeRetryTime(headers http.Header, now time.Time) time.Time {
	retryAfter := headers.Get("Retry-After")
	if seconds, err := strconv.ParseInt(retryAfter, 10, 64); err == nil && seconds >= 0 && seconds <= int64((1<<63-1)/time.Second) {
		return now.Add(max(time.Second, time.Duration(seconds)*time.Second))
	}
	if until, err := http.ParseTime(retryAfter); err == nil && until.After(now) {
		return until
	}
	if seconds, err := strconv.ParseInt(headers.Get("X-RateLimit-Reset"), 10, 64); err == nil {
		if until := time.Unix(seconds, 0); until.After(now) {
			return until
		}
	}
	return now.Add(15 * time.Second)
}

type linodeBucket int

const (
	linodeStandard linodeBucket = iota
	linodeCreate
	linodeList
)

type linodeQueue struct {
	mu      sync.Mutex
	changed chan struct{}
	active  bool
	pending [2]list.List
	next    [3]time.Time
}

var linodeRequests = &linodeQueue{changed: make(chan struct{})}

func (q *linodeQueue) notifyLocked() {
	close(q.changed)
	q.changed = make(chan struct{})
}

func (q *linodeQueue) acquire(ctx context.Context, bucket linodeBucket, priority bool) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	line := &q.pending[1]
	if priority {
		line = &q.pending[0]
	}
	ticket := line.PushBack(bucket)
	defer func() {
		line.Remove(ticket)
		q.notifyLocked()
	}()
	for ctx.Err() == nil {
		delay := time.Until(q.next[bucket])
		eligible := !q.active && (priority || q.pending[0].Len() == 0)
		if eligible && delay <= 0 {
			for earlier := line.Front(); earlier != ticket; earlier = earlier.Next() {
				if !q.next[earlier.Value.(linodeBucket)].After(time.Now()) {
					eligible = false
					break
				}
			}
			if eligible {
				q.active = true
				spacing := [...]time.Duration{100 * time.Millisecond, 1500 * time.Millisecond, 400 * time.Millisecond}
				q.next[bucket] = time.Now().Add(spacing[bucket])
				return nil
			}
		}
		changed := q.changed
		q.mu.Unlock()
		var timer *time.Timer
		var ready <-chan time.Time
		if eligible && delay > 0 {
			timer = time.NewTimer(delay)
			ready = timer.C
		}
		select {
		case <-ctx.Done():
		case <-changed:
		case <-ready:
		}
		if timer != nil {
			timer.Stop()
		}
		q.mu.Lock()
	}
	return ctx.Err()
}

func (q *linodeQueue) release(bucket linodeBucket, err error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	var limited *linodeRateLimitError
	if errors.As(err, &limited) && limited.until.After(q.next[bucket]) {
		q.next[bucket] = limited.until
	}
	q.active = false
	q.notifyLocked()
}

func requestLinode(ctx context.Context, bucket linodeBucket, priority bool, method, path string, body, out any, filter string) error {
	if err := linodeRequests.acquire(ctx, bucket, priority); err != nil {
		return err
	}
	request, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	err := providerRequest(request, "linode", method, path, body, out, filter)
	linodeRequests.release(bucket, err)
	return err
}

type linodeInstance struct {
	ID     int
	Label  string
	Region string
	Status string
	IPv4   []string
	Tags   []string
}

func createLinode(s *Session, userData string) (string, error) {
	// Limit queue wait, and leave time for cleanup if a request has an uncertain outcome.
	ctx, cancel := context.WithDeadline(context.Background(), minTime(time.Now().Add(2*time.Minute), s.effectiveExpiry().Add(-30*time.Second)))
	defer cancel()
	body := map[string]any{
		"label": s.Name, "region": s.Region, "type": linodePlan(), "image": "linode/ubuntu24.04",
		"root_pass": random() + "Aa1!", "booted": true, "tags": []string{"cloudvpn"},
		"metadata": map[string]string{"user_data": base64.StdEncoding.EncodeToString([]byte(userData))},
	}
	var instance linodeInstance
	for {
		err := requestLinode(ctx, linodeCreate, false, http.MethodPost, linodeInstances, body, &instance, "")
		var limited *linodeRateLimitError
		if !errors.As(err, &limited) {
			return strconv.Itoa(instance.ID), err
		}
		// A 429 explicitly rejected the POST. Transport errors may have created
		// an instance and must instead be reconciled by label during cleanup.
		if deadline, _ := ctx.Deadline(); !limited.until.Before(deadline) {
			return "", &apiError{"linode", http.StatusTooManyRequests, "File de création saturée. Réessaie plus tard."}
		}
	}
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func linodeIP(s *Session) (string, error) {
	ctx, cancel := context.WithDeadline(context.Background(), minTime(time.Now().Add(12*time.Second), s.effectiveExpiry()))
	defer cancel()
	var instance linodeInstance
	err := requestLinode(ctx, linodeStandard, false, http.MethodGet, instancePath(s), nil, &instance, "")
	if err != nil || instance.Status != "running" {
		return "", err
	}
	for _, ip := range instance.IPv4 {
		if validInstanceIP(ip) {
			return ip, nil
		}
	}
	return "", nil
}

func findLinodeInstance(s *Session) (string, error) {
	if !validSessionName(s.Name) || s.Region == "" {
		return "", errors.New("Nom ou région Linode invalide.")
	}
	// Linode labels are unique within the account.
	filter, err := json.Marshal(map[string]string{"label": s.Name})
	if err != nil {
		return "", err
	}
	var result struct {
		Data  []linodeInstance
		Pages int
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	if err := requestLinode(ctx, linodeList, true, http.MethodGet, linodeInstances, nil, &result, string(filter)); err != nil {
		return "", err
	}
	if result.Data == nil || result.Pages > 1 || len(result.Data) > 1 {
		return "", fmt.Errorf("Recherche Linode ambiguë pour %s.", s.Name)
	}
	if len(result.Data) == 0 {
		return "", nil
	}
	instance := result.Data[0]
	if instance.ID <= 0 || instance.Label != s.Name || instance.Region != s.Region || !slices.Contains(instance.Tags, "cloudvpn") {
		return "", fmt.Errorf("Instance Linode inattendue pour %s.", s.Name)
	}
	return strconv.Itoa(instance.ID), nil
}

func deleteLinode(s *Session) error {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	return requestLinode(ctx, linodeStandard, true, http.MethodDelete, instancePath(s), nil, nil, "")
}
