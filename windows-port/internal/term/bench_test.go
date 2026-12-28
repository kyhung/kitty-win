package term

import (
	"testing"
)

func benchData(n int) []byte {
	b := make([]byte, n)
	// printable ASCII with occasional newlines and simple CSI sequences
	for i := range b {
		switch i % 97 {
		case 96:
			b[i] = '\n'
		default:
			b[i] = byte('a' + i%26)
		}
	}
	return b
}

func BenchmarkWritePlainText(b *testing.B) {
	s := New(120, 40, Options{ScrollbackLines: -1})
	data := benchData(1 << 20) // 1 MiB
	b.SetBytes(int64(len(data)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.Write(data)
	}
}

func BenchmarkWriteMixed(b *testing.B) {
	s := New(120, 40, Options{ScrollbackLines: 1000})
	data := benchData(1 << 20)
	// sprinkle SGR and cursor moves
	mixed := make([]byte, 0, len(data)+len(data)/8)
	for i := 0; i < len(data); i++ {
		if i%512 == 0 {
			mixed = append(mixed, 0x1b, '[', '1', ';', '3', '1', 'm')
		}
		mixed = append(mixed, data[i])
	}
	b.SetBytes(int64(len(mixed)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.Write(mixed)
	}
}

func BenchmarkWriteScrolling(b *testing.B) {
	s := New(100, 24, Options{ScrollbackLines: 10000})
	line := []byte("the quick brown fox jumps over the lazy dog 0123456789\r\n")
	b.SetBytes(int64(len(line) * b.N))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.Write(line)
	}
}
