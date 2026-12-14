package chat

import (
	"context"
	"flag"
	"fmt"
	"time"

	"go.laravel.com/console"
)

// hibira-chat:outbox shows the outbox counts.
type outboxCommand struct{ c *Chat }

func (*outboxCommand) Name() string        { return "hibira-chat:outbox" }
func (*outboxCommand) Description() string { return "Show pending, dead and published chat hints" }

func (o *outboxCommand) Run(ctx context.Context, con *console.Console) error {
	svc, err := o.c.Service(ctx)
	if err != nil {
		return err
	}
	st, err := svc.Stats(ctx)
	if err != nil {
		return err
	}
	con.Table([]string{"Pending", "Dead", "Published"}, [][]string{{fmt.Sprint(st.Pending), fmt.Sprint(st.Dead), fmt.Sprint(st.Published)}})
	if st.Dead > 0 {
		con.Warn("Dead hints failed every attempt (check BROADCAST_CONNECTION and REVERB_*), then run hibira-chat:retry.")
	}
	return nil
}

// hibira-chat:retry makes dead hints pending again.
type retryCommand struct{ c *Chat }

func (*retryCommand) Name() string        { return "hibira-chat:retry" }
func (*retryCommand) Description() string { return "Retry chat hints that went dead" }

func (r *retryCommand) Run(ctx context.Context, con *console.Console) error {
	svc, err := r.c.Service(ctx)
	if err != nil {
		return err
	}
	n, err := svc.Retry(ctx)
	if err != nil {
		return err
	}
	con.Success(fmt.Sprintf("%d hints will be retried.", n))
	return nil
}

// hibira-chat:prune deletes published hints.
type pruneCommand struct {
	c     *Chat
	hours int
}

func (*pruneCommand) Name() string { return "hibira-chat:prune" }
func (*pruneCommand) Description() string {
	return "Delete published chat hints (messages are never touched)"
}

func (p *pruneCommand) Flags(flags *flag.FlagSet) {
	flags.IntVar(&p.hours, "hours", 24, "Delete hints published more than this many `hours` ago")
}

func (p *pruneCommand) Run(ctx context.Context, con *console.Console) error {
	svc, err := p.c.Service(ctx)
	if err != nil {
		return err
	}
	n, err := svc.Prune(ctx, time.Duration(p.hours)*time.Hour)
	if err != nil {
		return err
	}
	con.Success(fmt.Sprintf("Deleted %d published hints.", n))
	return nil
}

// hibira-chat:work publishes hints until stopped, for HIBIRA_CHAT_OUTBOX=off.
type workCommand struct{ c *Chat }

func (*workCommand) Name() string        { return "hibira-chat:work" }
func (*workCommand) Description() string { return "Publish chat hints until stopped" }
func (*workCommand) LongRunning() bool   { return true }

func (w *workCommand) Run(ctx context.Context, con *console.Console) error {
	con.Info("Publishing chat hints. Press Ctrl+C to stop.")
	for {
		if _, err := w.c.Publish(ctx); err != nil && ctx.Err() == nil {
			con.Error(err.Error())
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(w.c.cfg.OutboxEvery):
		}
	}
}
