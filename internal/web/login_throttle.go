package web

import (
	"math"
	"sync"
	"time"
)

const (
	// loginFailureWindow 是站主密码失败记录的滑动窗口长度。
	loginFailureWindow = 15 * time.Minute
	// loginFailuresPerIPLimit 是同一 IP 在窗口内允许的失败次数上限。
	loginFailuresPerIPLimit = 5
	// loginFailuresGlobalLimit 是全站在窗口内允许的失败次数上限。
	loginFailuresGlobalLimit = 50
	// maxTrackedLoginIPs 是登录失败限速跟踪的 IP 数量上限。
	maxTrackedLoginIPs = maxTrackedIPsPerTier
)

// loginThrottle 按滑动窗口统计站主密码提交失败次数，分两级：
// 同一 IP 在窗口内失败满 loginFailuresPerIPLimit 次后拒绝该 IP；
// 全站在窗口内失败满 loginFailuresGlobalLimit 次后拒绝所有 IP。
// 只有密码错误才计入，登录成功会清空该 IP 的失败记录。
type loginThrottle struct {
	mu     sync.Mutex
	ips    map[string][]time.Time // 每个IP 的失败时刻，按时间先后排列
	global []time.Time            // 全站失败时刻，按时间先后排列
}

func newLoginThrottle() *loginThrottle {
	return &loginThrottle{ips: make(map[string][]time.Time)}
}

// Allow 报告 ip 在 now 时刻能否提交站主密码；被拒绝时返回需要等待的秒数（至少 1）。
func (t *loginThrottle) Allow(ip string, now time.Time) (bool, int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pruneLocked(now)

	blocked := false
	var wait time.Duration
	if len(t.global) >= loginFailuresGlobalLimit {
		blocked = true
		wait = t.waitLocked(t.global, now)
	}
	if failures := t.ips[ip]; len(failures) >= loginFailuresPerIPLimit {
		blocked = true
		if ipWait := t.waitLocked(failures, now); ipWait > wait {
			wait = ipWait
		}
	}
	if !blocked {
		return true, 0
	}
	retryAfter := int(math.Ceil(wait.Seconds()))
	if retryAfter < 1 {
		retryAfter = 1
	}
	return false, retryAfter
}

// RecordFailure 在 now 时刻记入一次来自 ip 的密码错误。
func (t *loginThrottle) RecordFailure(ip string, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pruneLocked(now)

	if _, ok := t.ips[ip]; !ok && len(t.ips) >= maxTrackedLoginIPs {
		t.evictOldestIPLocked()
	}
	t.ips[ip] = append(t.ips[ip], now)
	t.global = append(t.global, now)
}

// Reset 清空 ip 的失败记录。
func (t *loginThrottle) Reset(ip string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.ips, ip)
}

// waitLocked 返回 failures 中最早一条记录滑出窗口所需的时长，调用前须持有 t.mu。
func (t *loginThrottle) waitLocked(failures []time.Time, now time.Time) time.Duration {
	return failures[0].Add(loginFailureWindow).Sub(now)
}

// pruneLocked 删除已经滑出窗口的失败记录，并移除没有剩余记录的 IP，调用前须持有 t.mu。
func (t *loginThrottle) pruneLocked(now time.Time) {
	cutoff := now.Add(-loginFailureWindow)
	t.global = dropExpired(t.global, cutoff)
	for ip, failures := range t.ips {
		remaining := dropExpired(failures, cutoff)
		if len(remaining) == 0 {
			delete(t.ips, ip)
			continue
		}
		t.ips[ip] = remaining
	}
}

// evictOldestIPLocked 在 IP 数量达到上限时删除最近一次失败最早的 IP，调用前须持有 t.mu。
func (t *loginThrottle) evictOldestIPLocked() {
	var oldestIP string
	var oldestTime time.Time
	for ip, failures := range t.ips {
		last := failures[len(failures)-1]
		if oldestIP == "" || last.Before(oldestTime) {
			oldestIP = ip
			oldestTime = last
		}
	}
	delete(t.ips, oldestIP)
}

// dropExpired 返回 failures 中时刻晚于 cutoff 的记录；failures 按时间先后排列。
func dropExpired(failures []time.Time, cutoff time.Time) []time.Time {
	i := 0
	for i < len(failures) && !failures[i].After(cutoff) {
		i++
	}
	return failures[i:]
}
