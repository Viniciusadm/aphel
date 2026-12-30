package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	warming       = time.Second
	patience      = 15 * time.Second
	slowestShare  = 95
	leastSpeed    = 0.9
	memoryLine    = "VmRSS:"
	kilobytesInMB = 1024
)

type Load struct {
	Seconds     int `json:"seconds"`
	Connections int `json:"connections"`
}

type speed struct {
	perSecond float64
	slowest   time.Duration
	memory    int
	refused   int
	stuck     int
}

func (m speed) String() string {
	return fmt.Sprintf("%.0f/s, 95%% em até %.1f ms, %d MB, %d recusas, %d sem resposta em %s",
		m.perSecond, float64(m.slowest.Microseconds())/1000, m.memory, m.refused, m.stuck, patience)
}

func (c *Comparison) load(ctx context.Context, step Step) error {
	var results [2]speed
	for index, side := range c.sides {
		if _, err := side.press(ctx, step, warming); err != nil {
			return err
		}
		result, err := side.press(ctx, step, time.Duration(step.Load.Seconds)*time.Second)
		if err != nil {
			return err
		}
		results[index] = result
	}
	var differences []Difference
	if results[1].refused+results[1].stuck > results[0].refused+results[0].stuck || results[1].perSecond < leastSpeed*results[0].perSecond {
		differences = []Difference{{"vazão", results[0].String(), results[1].String()}}
	}
	c.report(step, differences)
	fmt.Printf("        base: %s\n        nova: %s, %.2fx\n", results[0], results[1], results[1].perSecond/results[0].perSecond)
	return nil
}

func (s *Side) press(ctx context.Context, step Step, during time.Duration) (speed, error) {
	client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: step.Load.Connections}}
	defer client.CloseIdleConnections()
	var mu sync.Mutex
	var elapsed []time.Duration
	var result speed
	var failure error
	var group sync.WaitGroup
	started := time.Now()
	for range step.Load.Connections {
		group.Go(func() {
			for ctx.Err() == nil && time.Since(started) < during {
				limited, cancel := context.WithTimeout(ctx, patience)
				reply, err := s.sendWith(limited, client.Transport, step)
				cancel()
				mu.Lock()
				elapsed = append(elapsed, reply.Elapsed)
				switch {
				case errors.Is(err, context.DeadlineExceeded):
					result.stuck++
				case err != nil:
					failure = err
				case reply.Status >= http.StatusBadRequest:
					result.refused++
				}
				mu.Unlock()
				if err != nil {
					return
				}
			}
		})
	}
	group.Wait()
	if failure != nil {
		return result, failure
	}
	slices.Sort(elapsed)
	result.perSecond = float64(len(elapsed)) / time.Since(started).Seconds()
	result.slowest = elapsed[len(elapsed)*slowestShare/100]
	result.memory = memoryOf(s.process.Process.Pid)
	return result, ctx.Err()
}

func memoryOf(process int) int {
	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", process))
	if err != nil {
		return 0
	}
	for line := range strings.Lines(string(status)) {
		if value, found := strings.CutPrefix(line, memoryLine); found {
			kilobytes, _ := strconv.Atoi(strings.Fields(value)[0])
			return kilobytes / kilobytesInMB
		}
	}
	return 0
}
