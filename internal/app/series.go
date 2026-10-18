package app

// Series is a fixed-size ring of samples, oldest first when read.
type Series struct {
	buf  []float64
	head int
	n    int
}

func NewSeries(size int) *Series { return &Series{buf: make([]float64, size)} }

func (s *Series) Push(v float64) {
	s.buf[s.head] = v
	s.head = (s.head + 1) % len(s.buf)
	if s.n < len(s.buf) {
		s.n++
	}
}

func (s *Series) Len() int { return s.n }

func (s *Series) Last() float64 {
	if s.n == 0 {
		return 0
	}
	return s.buf[(s.head-1+len(s.buf))%len(s.buf)]
}

// Values returns up to the last n samples, oldest first.
func (s *Series) Values(n int) []float64 {
	if n > s.n {
		n = s.n
	}
	out := make([]float64, n)
	start := s.head - n
	for i := 0; i < n; i++ {
		out[i] = s.buf[((start+i)%len(s.buf)+len(s.buf))%len(s.buf)]
	}
	return out
}

func (s *Series) Max(n int) float64 {
	var m float64
	for _, v := range s.Values(n) {
		if v > m {
			m = v
		}
	}
	return m
}

// Scaled divides the last n samples by div, for graphs that want 0..1.
func (s *Series) Scaled(n int, div float64) []float64 {
	vs := s.Values(n)
	if div <= 0 {
		div = 1
	}
	for i := range vs {
		vs[i] /= div
	}
	return vs
}

// Bucket shrinks samples by averaging groups of k, so a long window fits a
// small graph.
func Bucket(vs []float64, k int) []float64 {
	if k <= 1 {
		return vs
	}
	var out []float64
	// Align buckets to the newest sample so the right edge stays live.
	start := len(vs) % k
	for i := start; i+k <= len(vs); i += k {
		var sum float64
		for _, v := range vs[i : i+k] {
			sum += v
		}
		out = append(out, sum/float64(k))
	}
	return out
}
