package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
	"time"
)

// A CLI transfer owns its interrupt handler only while copying. In a browser
// the request context supplies cancellation and there is no terminal output.
type transferOutput struct{}

func terminalTransfer(out io.Writer) (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	return context.WithValue(ctx, transferOutput{}, out), stop
}

type transferProgress struct {
	ctx         context.Context
	out         io.Writer
	stage       string
	total, done float64
	last        time.Time
}

func beginTransfer(ctx context.Context, stage string, size float64) *transferProgress {
	out, _ := ctx.Value(transferOutput{}).(io.Writer)
	p := &transferProgress{ctx: ctx, stage: stage, total: size}
	if out != nil && size >= 16<<20 {
		p.out = out
		p.last = time.Now()
		fmt.Fprintf(out, "%s · %.1f MiB · Control-C to cancel\n", stage, size/(1<<20))
	}
	return p
}

func (p *transferProgress) add(n int, passes int) {
	if p.out == nil || n <= 0 {
		return
	}
	// Trials and restores read the new data back. Count both passes without
	// suggesting that twice the source size will be written.
	p.done += float64(n) / float64(passes)
	if p.done < p.total && time.Since(p.last) < 2*time.Second {
		return
	}
	p.last = time.Now()
	fmt.Fprintf(p.out, "%s · %.1f / %.1f MiB · %.0f%%\n", p.stage, p.done/(1<<20), p.total/(1<<20), min(100, 100*p.done/p.total))
}

func (p *transferProgress) reader(src io.Reader, passes int) io.Reader {
	return mediaReader{ctx: p.ctx, file: src, read: func(n int) { p.add(n, passes) }}
}

func (p *transferProgress) Write(data []byte) (int, error) {
	if err := p.ctx.Err(); err != nil {
		return 0, err
	}
	p.add(len(data), 1)
	return len(data), nil
}
