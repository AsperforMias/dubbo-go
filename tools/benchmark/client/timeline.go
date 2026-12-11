/*
 * Licensed to the Apache Software Foundation (ASF) under one or more
 * contributor license agreements.  See the NOTICE file distributed with
 * this work for additional information regarding copyright ownership.
 * The ASF licenses this file to You under the Apache License, Version 2.0
 * (the "License"); you may not use this file except in compliance with
 * the License.  You may obtain a copy of the License at
 *
 *       http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package main

import (
	"context"
	"math"
	"sync"
	"time"
)

import (
	"github.com/dubbogo/gost/log/logger"

	"github.com/shirou/gopsutil/v3/process"
)

import (
	"dubbo.apache.org/dubbo-go/v3/tools/benchmark/internal/rtstats"
)

// TimelinePoint is one reading of the server during a run.
type TimelinePoint struct {
	// Seconds since the run started.
	T          float64 `json:"t"`
	Goroutines uint64  `json:"goroutines,omitempty"`
	RSSMB      float64 `json:"rss_mb,omitempty"`
}

// sampleServer reads the server's goroutines (through its pprof address) and
// RSS (through its PID) every interval until ctx ends, and returns the
// function that stops the sampling and hands back the readings.
func sampleServer(ctx context.Context, interval time.Duration, pid int, pprofAddr string) func() []TimelinePoint {
	var proc *process.Process
	if pid != 0 && pid <= math.MaxInt32 {
		var err error
		if proc, err = process.NewProcess(int32(pid)); err != nil {
			logger.Warnf("[WARN] Timeline cannot watch server PID %d: %v", pid, err)
		}
	}
	var fetchFailed bool
	ctx, cancel := context.WithCancel(ctx)
	var (
		points []TimelinePoint
		wg     sync.WaitGroup
	)
	start := time.Now()
	wg.Go(func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			p := TimelinePoint{T: time.Since(start).Seconds()}
			if pprofAddr != "" {
				fetchCtx, cancelFetch := context.WithTimeout(ctx, min(interval, 500*time.Millisecond))
				if s, err := rtstats.Fetch(fetchCtx, pprofAddr); err == nil {
					p.Goroutines = s.Goroutines
				} else if !fetchFailed {
					fetchFailed = true
					logger.Warnf("[WARN] Timeline cannot read server runtime stats: %v", err)
				}
				cancelFetch()
			}
			if proc != nil {
				if m, err := proc.MemoryInfo(); err == nil {
					p.RSSMB = float64(m.RSS) / 1024 / 1024
				}
			}
			if p.Goroutines > 0 || p.RSSMB > 0 {
				points = append(points, p)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
	return func() []TimelinePoint {
		cancel()
		wg.Wait()
		return points
	}
}
