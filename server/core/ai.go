package core

import (
	"context"
	"log"
	"time"
)

// The AI assistant itself runs in the Next.js console (web/src/app/api/ai).
// The core server owns its tables, its role permission and the clean-up.

// reportedPermissions hides the AI permissions while their switches are off,
// so the console shows nothing of them, whatever the role says.
func (s *Server) reportedPermissions(ai AISettings, u *User) Permissions {
	p := u.Perm
	p.UseAI = p.UseAI && ai.Enabled
	p.AIScreenshot = p.AIScreenshot && p.UseAI && ai.Screenshots
	return p
}

// PurgeAIConversations deletes conversations not touched for the given number
// of days; their messages go with them (ON DELETE CASCADE).
func (db *DB) PurgeAIConversations(ctx context.Context, days int) (int64, error) {
	res, err := db.ExecContext(ctx, `DELETE FROM ai_conversations
		WHERE updated_at < UTC_TIMESTAMP() - INTERVAL ? DAY`, days)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (db *DB) aiRetentionLoop(ctx context.Context, retention func() int) {
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		days := retention()
		if n, err := db.PurgeAIConversations(ctx, days); err != nil {
			log.Printf("remove old AI conversations: %v", err)
		} else if n > 0 {
			log.Printf("removed %d AI conversation(s) older than %d days", n, days)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
