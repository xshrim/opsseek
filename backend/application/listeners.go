package application

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"
)

const listenerFreshness = time.Minute
const maxListenerRefreshJobs = 4
const maxConcurrentListenerLookups = 4

// Reads serve stored endpoints immediately. Stale endpoints are refreshed with
// bounded work across all applications, preserving old values on probe failure.
func (s *Service) scheduleListeningAddress(ctx context.Context, item Application) {
	writer, ok := s.store.(listenerAddressWriter)
	if s.listenerResolver == nil || !ok || item.ID == "" || len(item.Instances) == 0 {
		return
	}
	fresh := true
	for _, instance := range item.Instances {
		if instance.EndpointsPending || instance.EndpointsCheckedAt == nil || time.Since(*instance.EndpointsCheckedAt) >= listenerFreshness {
			fresh = false
			break
		}
	}
	if fresh {
		return
	}
	s.listenerRefreshMu.Lock()
	if _, refreshing := s.listenerRefreshes[item.ID]; refreshing {
		s.listenerRefreshMu.Unlock()
		return
	}
	select {
	case s.listenerJobs <- struct{}{}:
	default:
		s.listenerRefreshMu.Unlock()
		return
	}
	s.listenerRefreshes[item.ID] = struct{}{}
	s.listenerRefreshMu.Unlock()
	background := context.WithoutCancel(ctx)
	go func() {
		defer func() {
			<-s.listenerJobs
			s.listenerRefreshMu.Lock()
			delete(s.listenerRefreshes, item.ID)
			s.listenerRefreshMu.Unlock()
		}()
		resolveCtx, cancel := context.WithTimeout(background, 10*time.Second)
		defer cancel()
		bindings := make([]Instance, 0, len(item.Instances))
		seenBindings := make(map[string]struct{}, len(item.Instances))
		for _, instance := range item.Instances {
			selector, err := json.Marshal(instance.Selector)
			if err != nil {
				slog.Warn("encode application listener selector", "application_id", item.ID, "error", err)
				continue
			}
			key := instance.RuntimeKind + "\x00" + instance.TargetResourceID + "\x00" + string(selector)
			if _, exists := seenBindings[key]; exists {
				continue
			}
			seenBindings[key] = struct{}{}
			bindings = append(bindings, instance)
		}
		if len(bindings) == 0 {
			return
		}
		type result struct {
			key    string
			values []string
			err    error
		}
		results := make(chan result, len(bindings))
		jobs := make(chan Instance)
		var wg sync.WaitGroup
		for range min(maxConcurrentListenerLookups, len(bindings)) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for instance := range jobs {
					select {
					case s.listenerSlots <- struct{}{}:
					case <-resolveCtx.Done():
						return
					}
					values, err := s.listenerResolver.ResolveApplicationListeners(resolveCtx, instance.RuntimeKind, instance.TargetResourceID, instance.Selector)
					<-s.listenerSlots
					selector, _ := json.Marshal(instance.Selector)
					key := instance.RuntimeKind + "\x00" + instance.TargetResourceID + "\x00" + string(selector)
					results <- result{key: key, values: values, err: err}
				}
			}()
		}
		go func() {
			defer close(jobs)
			for _, instance := range bindings {
				select {
				case jobs <- instance:
				case <-resolveCtx.Done():
					return
				}
			}
		}()
		go func() {
			wg.Wait()
			close(results)
		}()
		bindingAddresses := make(map[string][]string, len(bindings))
		for result := range results {
			if result.err != nil {
				slog.Warn("resolve application listener address", "application_id", item.ID, "error", result.err)
				continue
			}
			values := make([]string, 0, len(result.values))
			seen := map[string]struct{}{}
			for _, value := range result.values {
				value = strings.TrimSpace(value)
				if value == "" {
					continue
				}
				if _, exists := seen[value]; exists {
					continue
				}
				seen[value] = struct{}{}
				values = append(values, value)
			}
			sortInstanceEndpoints(values)
			bindingAddresses[result.key] = values
		}
		instanceAddresses := make(map[string][]string, len(item.Instances))
		for _, instance := range item.Instances {
			selector, err := json.Marshal(instance.Selector)
			if err != nil {
				continue
			}
			key := instance.RuntimeKind + "\x00" + instance.TargetResourceID + "\x00" + string(selector)
			if value, ok := bindingAddresses[key]; ok {
				instanceAddresses[instance.ID] = value
			}
		}
		writeCtx, writeCancel := context.WithTimeout(background, 5*time.Second)
		defer writeCancel()
		if err := writer.SetInstanceEndpoints(writeCtx, item.ID, item.UpdatedAt, instanceAddresses); err != nil {
			slog.Warn("store application listener address", "application_id", item.ID, "error", err)
		}
	}()
}
