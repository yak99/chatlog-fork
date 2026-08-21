package repository

import (
	"context"
	"strings"
	"time"

	"github.com/sjzar/chatlog/internal/errors"
	"github.com/sjzar/chatlog/internal/model"
)

type momentDataSource interface {
	GetMoments(ctx context.Context, startTime, endTime time.Time) ([]*model.Moment, error)
}

// GetMoments 获取、补全并过滤朋友圈记录。
func (r *Repository) GetMoments(ctx context.Context, startTime, endTime time.Time, user, keyword string, limit, offset int) ([]*model.Moment, error) {
	ds, ok := r.ds.(momentDataSource)
	if !ok {
		return nil, errors.MomentsUnsupported()
	}
	moments, err := ds.GetMoments(ctx, startTime, endTime)
	if err != nil {
		return nil, err
	}

	user = strings.TrimSpace(strings.ToLower(user))
	keyword = strings.TrimSpace(strings.ToLower(keyword))
	filtered := make([]*model.Moment, 0, len(moments))
	for _, moment := range moments {
		if contact := r.getFullContact(moment.UserName); contact != nil {
			if displayName := contact.DisplayName(); displayName != "" {
				moment.NickName = displayName
			}
		}
		if user != "" && !containsFold(moment.UserName, user) && !containsFold(moment.NickName, user) {
			continue
		}
		if keyword != "" && !momentContains(moment, keyword) {
			continue
		}
		filtered = append(filtered, moment)
	}

	if offset < 0 {
		offset = 0
	}
	if offset >= len(filtered) {
		return []*model.Moment{}, nil
	}
	end := len(filtered)
	if limit > 0 && offset+limit < end {
		end = offset + limit
	}
	return filtered[offset:end], nil
}

func containsFold(value, lowerNeedle string) bool {
	return strings.Contains(strings.ToLower(value), lowerNeedle)
}

func momentContains(moment *model.Moment, keyword string) bool {
	if containsFold(moment.Content, keyword) || containsFold(moment.Title, keyword) ||
		containsFold(moment.Description, keyword) || containsFold(moment.Link, keyword) {
		return true
	}
	for _, comment := range moment.Comments {
		if containsFold(comment.Content, keyword) || containsFold(comment.NickName, keyword) {
			return true
		}
	}
	return false
}
