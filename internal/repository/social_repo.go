package repository

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/Ryusaaa/ieum-backend/internal/domain"
	"github.com/jackc/pgx/v5"
)

var (
	ErrSelfFriend = errors.New("cannot add yourself as a friend")
	ErrEmptyBody  = errors.New("feed post body is required")
)

type FriendView struct {
	UserID      string `json:"user_id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Level       int    `json:"level"`
	StreakDays  int    `json:"streak_days"`
	Status      string `json:"status"`
	Direction   string `json:"direction"`
}

type FeedPostView struct {
	ID          string    `json:"id"`
	AuthorID    string    `json:"author_id"`
	Username    string    `json:"username"`
	DisplayName string    `json:"display_name"`
	PostType    string    `json:"post_type"`
	Body        string    `json:"body"`
	CreatedAt   time.Time `json:"created_at"`
}

func (s *PostgresStore) ListFriends(ctx context.Context, userID string) ([]FriendView, error) {
	rows, err := s.pool.Query(
		ctx,
		`SELECT user_id, username, display_name, level, streak_days, status, direction
		 FROM (
		     SELECT DISTINCT ON (p.user_id)
		            p.user_id,
		            COALESCE(p.username, '') AS username,
		            p.display_name,
		            ps.level,
		            ps.streak_days,
		            f.status,
		            CASE
		                WHEN f.status = 'accepted' THEN 'friend'
		                WHEN f.addressee_id = $1 THEN 'incoming'
		                ELSE 'outgoing'
		            END AS direction,
		            f.updated_at
		     FROM friendships f
		     JOIN profiles p ON p.user_id = CASE WHEN f.requester_id = $1 THEN f.addressee_id ELSE f.requester_id END
		     JOIN profile_stats ps ON ps.user_id = p.user_id
		     WHERE (f.requester_id = $1 OR f.addressee_id = $1) AND f.status IN ('accepted', 'pending')
		     ORDER BY p.user_id, f.updated_at DESC
		 ) sub
		 ORDER BY updated_at DESC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	friends := make([]FriendView, 0)
	for rows.Next() {
		var item FriendView
		if err := rows.Scan(
			&item.UserID,
			&item.Username,
			&item.DisplayName,
			&item.Level,
			&item.StreakDays,
			&item.Status,
			&item.Direction,
		); err != nil {
			return nil, err
		}
		friends = append(friends, item)
	}
	return friends, rows.Err()
}

func (s *PostgresStore) AddFriendByUsername(
	ctx context.Context,
	friendshipID string,
	requesterID string,
	rawUsername string,
) (FriendView, error) {
	handle := domain.NormalizeUsername(rawUsername)
	var targetID string
	var view FriendView
	err := s.pool.QueryRow(
		ctx,
		`SELECT p.user_id, COALESCE(p.username, ''), p.display_name, ps.level, ps.streak_days
		 FROM profiles p
		 JOIN profile_stats ps ON ps.user_id = p.user_id
		 WHERE LOWER(p.username) = $1`,
		handle,
	).Scan(&targetID, &view.Username, &view.DisplayName, &view.Level, &view.StreakDays)
	if errors.Is(err, pgx.ErrNoRows) {
		return FriendView{}, ErrNotFound
	}
	if err != nil {
		return FriendView{}, err
	}
	if targetID == requesterID {
		return FriendView{}, ErrSelfFriend
	}

	var existingReq string
	var existingStatus string
	pairErr := s.pool.QueryRow(
		ctx,
		`SELECT requester_id::TEXT, status
		 FROM friendships
		 WHERE (requester_id = $1 AND addressee_id = $2)
		    OR (requester_id = $2 AND addressee_id = $1)
		 ORDER BY updated_at DESC
		 LIMIT 1`,
		requesterID,
		targetID,
	).Scan(&existingReq, &existingStatus)
	if pairErr == nil && existingStatus == "accepted" {
		view.UserID = targetID
		view.Status = "accepted"
		view.Direction = "friend"
		return view, nil
	}
	if pairErr == nil && existingStatus == "pending" && existingReq == targetID {
		_, err = s.pool.Exec(
			ctx,
			`UPDATE friendships
			 SET status = 'accepted', updated_at = NOW()
			 WHERE requester_id = $1 AND addressee_id = $2`,
			targetID,
			requesterID,
		)
		if err != nil {
			return FriendView{}, err
		}
		view.UserID = targetID
		view.Status = "accepted"
		view.Direction = "friend"
		return view, nil
	}
	_, err = s.pool.Exec(
		ctx,
		`INSERT INTO friendships (id, requester_id, addressee_id, status)
		 VALUES ($1, $2, $3, 'pending')
		 ON CONFLICT (requester_id, addressee_id)
		 DO UPDATE SET updated_at = NOW()`,
		friendshipID,
		requesterID,
		targetID,
	)
	if err != nil {
		return FriendView{}, err
	}
	view.UserID = targetID
	view.Status = "pending"
	view.Direction = "outgoing"
	return view, nil
}

func (s *PostgresStore) RespondFriendRequest(
	ctx context.Context,
	addresseeID string,
	rawUsername string,
	accept bool,
) (FriendView, error) {
	handle := domain.NormalizeUsername(rawUsername)
	var requesterID string
	var view FriendView
	err := s.pool.QueryRow(
		ctx,
		`SELECT p.user_id, COALESCE(p.username, ''), p.display_name, ps.level, ps.streak_days
		 FROM profiles p
		 JOIN profile_stats ps ON ps.user_id = p.user_id
		 WHERE LOWER(p.username) = $1`,
		handle,
	).Scan(&requesterID, &view.Username, &view.DisplayName, &view.Level, &view.StreakDays)
	if errors.Is(err, pgx.ErrNoRows) {
		return FriendView{}, ErrNotFound
	}
	if err != nil {
		return FriendView{}, err
	}

	if accept {
		tag, execErr := s.pool.Exec(
			ctx,
			`UPDATE friendships
			 SET status = 'accepted', updated_at = NOW()
			 WHERE requester_id = $1 AND addressee_id = $2 AND status = 'pending'`,
			requesterID,
			addresseeID,
		)
		if execErr != nil {
			return FriendView{}, execErr
		}
		if tag.RowsAffected() == 0 {
			return FriendView{}, ErrNotFound
		}
		view.UserID = requesterID
		view.Status = "accepted"
		view.Direction = "friend"
		return view, nil
	}

	tag, execErr := s.pool.Exec(
		ctx,
		`DELETE FROM friendships
		 WHERE requester_id = $1 AND addressee_id = $2 AND status = 'pending'`,
		requesterID,
		addresseeID,
	)
	if execErr != nil {
		return FriendView{}, execErr
	}
	if tag.RowsAffected() == 0 {
		return FriendView{}, ErrNotFound
	}
	view.UserID = requesterID
	view.Status = "declined"
	view.Direction = "incoming"
	return view, nil
}

func (s *PostgresStore) ListFeedPosts(ctx context.Context, userID string) ([]FeedPostView, error) {
	rows, err := s.pool.Query(
		ctx,
		`SELECT fp.id, fp.author_id, COALESCE(p.username, ''), p.display_name, fp.post_type, fp.body, fp.created_at
		 FROM feed_posts fp
		 JOIN profiles p ON p.user_id = fp.author_id
		 WHERE fp.author_id = $1
		    OR fp.author_id IN (
		        SELECT CASE WHEN f.requester_id = $1 THEN f.addressee_id ELSE f.requester_id END
		        FROM friendships f
		        WHERE (f.requester_id = $1 OR f.addressee_id = $1) AND f.status = 'accepted'
		    )
		 ORDER BY fp.created_at DESC
		 LIMIT 40`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	posts := make([]FeedPostView, 0)
	for rows.Next() {
		var post FeedPostView
		if err := rows.Scan(
			&post.ID,
			&post.AuthorID,
			&post.Username,
			&post.DisplayName,
			&post.PostType,
			&post.Body,
			&post.CreatedAt,
		); err != nil {
			return nil, err
		}
		posts = append(posts, post)
	}
	return posts, rows.Err()
}

func (s *PostgresStore) CreateFeedPost(
	ctx context.Context,
	postID string,
	authorID string,
	postType string,
	body string,
) (FeedPostView, error) {
	trimmed := strings.TrimSpace(body)
	if trimmed == "" {
		return FeedPostView{}, ErrEmptyBody
	}
	kind := strings.TrimSpace(postType)
	if kind != "milestone" && kind != "streak" && kind != "note" {
		kind = "note"
	}

	var createdAt time.Time
	if err := s.pool.QueryRow(
		ctx,
		`INSERT INTO feed_posts (id, author_id, post_type, body)
		 VALUES ($1, $2, $3, $4)
		 RETURNING created_at`,
		postID,
		authorID,
		kind,
		trimmed,
	).Scan(&createdAt); err != nil {
		return FeedPostView{}, err
	}

	var view FeedPostView
	err := s.pool.QueryRow(
		ctx,
		`SELECT COALESCE(username, ''), display_name FROM profiles WHERE user_id = $1`,
		authorID,
	).Scan(&view.Username, &view.DisplayName)
	if err != nil {
		return FeedPostView{}, err
	}
	view.ID = postID
	view.AuthorID = authorID
	view.PostType = kind
	view.Body = trimmed
	view.CreatedAt = createdAt
	return view, nil
}
