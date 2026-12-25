package pbs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/katbyte/pandorest/client"
)

// UPID is what a task's ID says of it. A task is named everywhere by its UPID, UPID:node:pid:pstart:task:starttime:type:id:user:, which holds when it
// started where nothing else does: a job's last run gives only when it ended.
type UPID struct {
	// Node is the server the task ran on, as the server names itself.
	Node string
	// PID is the process that ran it, and PStart when that process started, in clock ticks since the machine started.
	PID, PStart int64
	// Task tells apart the tasks one process starts in the same second.
	Task int64
	// Started is when the task started.
	Started time.Time
	// Type is what kind of task it is: backup, garbage_collection, verificationjob, syncjob, prunejob and so on.
	Type string
	// ID is what the task was about, as the task list's worker_id gives it: a datastore, a job, or store:type/id for a backup.
	ID string
	// User is who started it: a user, or a token as user@realm!name.
	User string
}

// ParseUPID reads a task's ID.
func ParseUPID(upid string) (UPID, error) {
	parts := strings.Split(upid, ":")
	if len(parts) != 10 || parts[0] != "UPID" || parts[9] != "" {
		return UPID{}, fmt.Errorf("%q is not a task ID, which reads UPID:node:pid:pstart:task:starttime:type:id:user: with a colon last", upid)
	}

	var numbers [4]int64
	for i, part := range parts[2:6] {
		n, err := strconv.ParseInt(part, 16, 64)
		if err != nil {
			return UPID{}, fmt.Errorf("%q is not a task ID: %q is not a hexadecimal number", upid, part)
		}
		numbers[i] = n
	}

	id, err := unescape(parts[7])
	if err != nil {
		return UPID{}, fmt.Errorf("%q is not a task ID: %w", upid, err)
	}

	return UPID{
		Node:    parts[1],
		PID:     numbers[0],
		PStart:  numbers[1],
		Task:    numbers[2],
		Started: time.Unix(numbers[3], 0).UTC(),
		Type:    parts[6],
		ID:      id,
		User:    parts[8],
	}, nil
}

// unescape is a task's ID as the task list gives it, from the way a UPID writes it: a dash stands for a slash, and \xHH for any other character a
// name cannot hold, a dash and a colon among them.
func unescape(s string) (string, error) {
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '-':
			out.WriteByte('/')
		case strings.HasPrefix(s[i:], `\x`) && i+4 <= len(s):
			b, err := strconv.ParseUint(s[i+2:i+4], 16, 8)
			if err != nil {
				return "", fmt.Errorf("%q in %q is not a character written as \\xHH", s[i:i+4], s)
			}
			out.WriteByte(byte(b))
			i += 3
		case s[i] == '\\':
			return "", fmt.Errorf("%q ends in a \\ that writes no character", s)
		default:
			out.WriteByte(s[i])
		}
	}

	return out.String(), nil
}

// TaskLog is part of a task's log. Lines holds what was read, and Total how many lines the whole log has.
type TaskLog struct {
	Lines []GetNodesByNodeTasksByUpidLogAnswer
	Total int
}

// ReadTaskLog reads part of a task's log, with how long the whole of it is: from the line numbered from, counted from 1 as each line's N is, and at
// most limit lines, or the rest of the log for a limit of 0. The server sends the length beside the lines, not with them, so the generated
// GetNodesByNodeTasksByUpidLog, which reads the lines, cannot say it.
func (c Client) ReadTaskLog(ctx context.Context, upid string, from, limit int) (TaskLog, error) {
	if from < 0 || limit < 0 {
		return TaskLog{}, errors.New("a task's log is read from a line and for a number of lines, neither of them below 0")
	}

	// the server reads a start of 0 as the first line, numbered 1
	res, err := c.GetNodesByNodeTasksByUpidLog(client.KeepAnswers(ctx), Node, upid, GetNodesByNodeTasksByUpidLogOptions{Start: new(int64(from)), Limit: new(int64(limit))})
	if err != nil {
		return TaskLog{}, err
	}

	var whole struct {
		Total *int `json:"total"`
	}
	if res.HttpResponse == nil || res.HttpResponse.Body == nil {
		return TaskLog{}, errors.New("the server answered, and its answer was not kept to read the log's length from")
	}
	if err := json.NewDecoder(res.HttpResponse.Body).Decode(&whole); err != nil {
		return TaskLog{}, fmt.Errorf("reading how long the task's log is: %w", err)
	}
	if whole.Total == nil {
		return TaskLog{}, errors.New("the server sent the task's log without saying how long it is")
	}

	return TaskLog{Lines: res.Answer, Total: *whole.Total}, nil
}
