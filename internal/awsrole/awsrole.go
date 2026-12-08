// Package awsrole assumes AWS roles for writ serve's runs and hands the
// credentials to providers. Each run gets temporary credentials from STS,
// with a role session name and a source identity that name who asked, so
// CloudTrail shows them. Providers fetch the credentials from a loopback
// endpoint that speaks the AWS SDKs' container credentials protocol, with
// a token for each run, so the endpoint can assume the role again before
// the credentials expire and refuse the token once the run ends. A session
// may carry session tags, which IAM policies read as aws:PrincipalTag.
package awsrole

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/aws/aws-sdk-go-v2/service/sts/types"
	"github.com/aws/smithy-go"
)

// Session is one AssumeRole request.
type Session struct {
	Role string // the role's ARN
	// Name is the role session name, which CloudTrail shows with each
	// call the session makes.
	Name string
	// SourceIdentity names the principal behind the session. AWS keeps it
	// on every session chained from this one.
	SourceIdentity string
	Duration       time.Duration
	// Tags are the session's tags, none when empty. None is transitive,
	// so a session chained from this one carries none of them. STS
	// refuses tags unless the role's trust policy allows sts:TagSession.
	Tags []Tag
}

// Tag is a session tag. An IAM policy reads its value as
// aws:PrincipalTag/KEY.
type Tag struct{ Key, Value string }

// Bounds STS sets on session tags.
const (
	MaxTags     = 50
	maxTagKey   = 128
	maxTagValue = 256
)

// tagText matches a tag key or value of only the characters STS allows.
var tagText = regexp.MustCompile(`^[\p{L}\p{Z}\p{N}_.:/=+\-@]*$`)

// CheckTags checks tags against the rules of STS: at most 50, each key of
// 1 to 128 characters that does not start with aws: and is not another's
// in other case, each value of at most 256 characters, and both of only
// letters, digits, spaces, and _ . : / = + - @. It changes nothing: a tag
// that breaks a rule is an error, which names it. STS also bounds the
// packed size of the tags with the session's policies, which only STS
// measures, and refuses a request past it with PackedPolicyTooLarge.
func CheckTags(tags []Tag) error {
	if len(tags) > MaxTags {
		return fmt.Errorf("%d session tags, and STS takes at most %d", len(tags), MaxTags)
	}
	seen := map[string]string{}
	for _, t := range tags {
		var why string
		switch {
		case !utf8.ValidString(t.Key) || !utf8.ValidString(t.Value):
			why = "is not UTF-8"
		case t.Key == "":
			why = "has an empty key"
		case utf8.RuneCountInString(t.Key) > maxTagKey:
			why = fmt.Sprintf("has a key of %d characters, and STS takes at most %d", utf8.RuneCountInString(t.Key), maxTagKey)
		case strings.HasPrefix(strings.ToLower(t.Key), "aws:"):
			why = "has a key that starts with aws:, which AWS keeps for itself"
		case !tagText.MatchString(t.Key):
			why = "has a key with a character STS refuses; a key holds only letters, digits, spaces, and _ . : / = + - @"
		case utf8.RuneCountInString(t.Value) > maxTagValue:
			why = fmt.Sprintf("has a value of %d characters, and STS takes at most %d", utf8.RuneCountInString(t.Value), maxTagValue)
		case !tagText.MatchString(t.Value):
			why = "has a value with a character STS refuses; a value holds only letters, digits, spaces, and _ . : / = + - @"
		case seen[strings.ToLower(t.Key)] != "":
			why = fmt.Sprintf("has the key of tag %s, as STS compares keys, in any case", seen[strings.ToLower(t.Key)])
		}
		if why != "" {
			return fmt.Errorf("session tag %q = %q %s", t.Key, t.Value, why)
		}
		seen[strings.ToLower(t.Key)] = t.Key
	}
	return nil
}

// AssumedSession is a role session the control plane assumed. From is
// when its first credentials were issued, and Until when its last ones
// expire.
type AssumedSession struct {
	Role, Name, SourceIdentity string
	From, Until                time.Time
}

// Credentials are temporary credentials from STS.
type Credentials struct {
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
	Expires         time.Time
}

// Assumer assumes roles. *STS is one.
type Assumer interface {
	Assume(ctx context.Context, s Session) (Credentials, error)
}

// Bounds AWS sets on a session.
const (
	MinDuration = 15 * time.Minute
	MaxDuration = 12 * time.Hour
	maxName     = 64
)

// roleARN matches an IAM role's ARN in any partition.
var roleARN = regexp.MustCompile(`^arn:aws(-cn|-us-gov|-iso|-iso-b|-iso-e|-iso-f|-eusc)?:iam::[0-9]{12}:role/[\w+=,.@/-]{1,512}$`)

// CheckRoleARN reports whether s is an IAM role's ARN.
func CheckRoleARN(s string) error {
	if !roleARN.MatchString(s) {
		return fmt.Errorf("%q is not an IAM role's ARN, such as arn:aws:iam::111111111111:role/writ-plan", s)
	}
	return nil
}

// AccountOf returns the account id of a role's ARN.
func AccountOf(role string) string {
	f := strings.Split(role, ":")
	if len(f) < 5 {
		return ""
	}
	return f[4]
}

// badChar matches a character STS refuses in a role session name and a
// source identity.
var badChar = regexp.MustCompile(`[^\w+=,.@-]`)

func clean(s string) string { return badChar.ReplaceAllString(s, "-") }

// SessionName is writ-NAME-RUN, with characters STS refuses replaced by
// "-". STS allows 64 characters, so a long NAME is cut to fit and RUN is
// kept whole.
func SessionName(name, run string) string {
	name, run = clean(name), clean(run)
	room := maxName - len("writ--") - len(run)
	if room < 1 {
		return ("writ-" + run)[:maxName]
	}
	if len(name) > room {
		name = name[:room]
	}
	return "writ-" + name + "-" + run
}

// SourceIdentity is s with characters STS refuses replaced by "-", cut to
// 64 characters.
func SourceIdentity(s string) string {
	s = clean(s)
	if len(s) > maxName {
		s = s[:maxName]
	}
	return s
}

// STS assumes roles through the AWS SDK as the control plane's own
// identity: the SDK's default chain of environment, shared files, and the
// instance's role.
type STS struct {
	client *sts.Client
}

// STSOptions configures NewSTS.
type STSOptions struct {
	Region string
	// Endpoint replaces the regional STS endpoint, for an interface VPC
	// endpoint or a test. "" uses the SDK's.
	Endpoint string
}

// NewSTS loads the control plane's AWS identity. It contacts nothing:
// the SDK resolves credentials on the first call.
func NewSTS(ctx context.Context, o STSOptions) (*STS, error) {
	cfg, err := config.LoadDefaultConfig(ctx, config.WithRegion(o.Region))
	if err != nil {
		return nil, fmt.Errorf("load the control plane's AWS identity: %w", err)
	}
	client := sts.NewFromConfig(cfg, func(so *sts.Options) {
		if o.Endpoint != "" {
			so.BaseEndpoint = aws.String(o.Endpoint)
		}
	})
	return &STS{client: client}, nil
}

// DeniedError is STS refusing to assume a role.
type DeniedError struct {
	Role string
	// Code is STS's error code, such as AccessDenied, when STS answered.
	Code string
	Err  error
}

func (e *DeniedError) Error() string {
	return fmt.Sprintf("assume role %s: %v", e.Role, e.Err)
}

func (e *DeniedError) Unwrap() error { return e.Err }

// Assume calls sts:AssumeRole with s. Tags that CheckTags refuses are
// an error before any request.
func (c *STS) Assume(ctx context.Context, s Session) (Credentials, error) {
	if err := CheckTags(s.Tags); err != nil {
		return Credentials{}, err
	}
	in := &sts.AssumeRoleInput{
		RoleArn:         aws.String(s.Role),
		RoleSessionName: aws.String(s.Name),
		DurationSeconds: aws.Int32(int32(s.Duration / time.Second)),
	}
	if s.SourceIdentity != "" {
		in.SourceIdentity = aws.String(s.SourceIdentity)
	}
	for _, t := range s.Tags {
		in.Tags = append(in.Tags, types.Tag{Key: aws.String(t.Key), Value: aws.String(t.Value)})
	}
	out, err := c.client.AssumeRole(ctx, in)
	if err != nil {
		var api smithy.APIError
		code := ""
		if errors.As(err, &api) {
			code = api.ErrorCode()
			err = fmt.Errorf("%s: %s", code, api.ErrorMessage())
		}
		return Credentials{}, &DeniedError{Role: s.Role, Code: code, Err: err}
	}
	cr := out.Credentials
	if cr == nil || cr.AccessKeyId == nil || cr.SecretAccessKey == nil || cr.SessionToken == nil || cr.Expiration == nil {
		return Credentials{}, &DeniedError{Role: s.Role, Err: errors.New("STS answered without credentials")}
	}
	return Credentials{AccessKeyID: *cr.AccessKeyId, SecretAccessKey: *cr.SecretAccessKey, SessionToken: *cr.SessionToken, Expires: *cr.Expiration}, nil
}
