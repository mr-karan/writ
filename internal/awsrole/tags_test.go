package awsrole_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mr-karan/writ/internal/awsrole"
	"github.com/mr-karan/writ/internal/awsrole/ststest"
)

// A session with tags sends each one, and none as transitive, in the
// AssumeRole request; a session without tags sends no tag field. A role
// whose trust policy does not allow sts:TagSession is refused by STS, and
// the refusal names the role.
func TestAssumeRoleTags(t *testing.T) {
	controlPlane(t)
	st := ststest.New()
	defer st.Close()
	c, err := awsrole.NewSTS(context.Background(), awsrole.STSOptions{Region: "eu-west-1", Endpoint: st.URL})
	if err != nil {
		t.Fatal(err)
	}
	tags := []awsrole.Tag{{"writ:stack", "network/vpc"}, {"writ:env", "prod"}, {"writ:run-kind", "apply"}, {"writ:plan", "P7JQ3"}}
	for _, tc := range []struct {
		name string
		tags []awsrole.Tag
		want map[string]string
	}{
		{"no tags", nil, nil},
		{"tags", tags, map[string]string{"writ:stack": "network/vpc", "writ:env": "prod", "writ:run-kind": "apply", "writ:plan": "P7JQ3"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sess := awsrole.Session{Role: "arn:aws:iam::222222222222:role/writ-apply", Name: "writ-ci-RUN1", SourceIdentity: "gitlab-4242-1", Duration: 15 * time.Minute, Tags: tc.tags}
			got, err := c.Assume(context.Background(), sess)
			if err != nil {
				t.Fatal(err)
			}
			issued, ok := st.Issued(got.AccessKeyID)
			if !ok || !reflect.DeepEqual(issued.Tags, tc.want) || len(issued.TransitiveTagKeys) != 0 || issued.Duration != 15*time.Minute {
				t.Fatalf("STS issued %+v, want tags %v, none transitive, for 15m", issued, tc.want)
			}
			reqs := st.Requests()
			var fields int
			for k := range reqs[len(reqs)-1].Form {
				if strings.HasPrefix(k, "Tags.") || strings.HasPrefix(k, "TransitiveTagKeys") {
					fields++
				}
			}
			if fields != 2*len(tc.tags) {
				t.Errorf("the request has %d tag fields, want %d: %v", fields, 2*len(tc.tags), reqs[len(reqs)-1].Form)
			}
		})
	}
	t.Run("a trust policy without sts:TagSession", func(t *testing.T) {
		role := "arn:aws:iam::222222222222:role/writ-untagged"
		st.DenyTags(role)
		_, err := c.Assume(context.Background(), awsrole.Session{Role: role, Name: "writ-ci-RUN2", Duration: 15 * time.Minute, Tags: tags})
		var denied *awsrole.DeniedError
		if !errors.As(err, &denied) || denied.Role != role || !strings.Contains(err.Error(), "sts:TagSession") {
			t.Fatalf("a tagged session of a role that refuses tags: %v", err)
		}
		if _, err := c.Assume(context.Background(), awsrole.Session{Role: role, Name: "writ-ci-RUN3", Duration: 15 * time.Minute}); err != nil {
			t.Fatalf("an untagged session of the same role: %v", err)
		}
	})
	t.Run("a tag STS refuses is never sent", func(t *testing.T) {
		n := len(st.Requests())
		_, err := c.Assume(context.Background(), awsrole.Session{Role: "arn:aws:iam::222222222222:role/writ-apply", Name: "writ-ci-RUN4", Duration: 15 * time.Minute,
			Tags: []awsrole.Tag{{"writ:stack", "app#1"}}})
		if err == nil || !strings.Contains(err.Error(), `"writ:stack"`) || len(st.Requests()) != n {
			t.Fatalf("a refused tag: %v, and %d requests", err, len(st.Requests())-n)
		}
	})
}

func TestCheckTags(t *testing.T) {
	many := make([]awsrole.Tag, awsrole.MaxTags+1)
	for i := range many {
		many[i] = awsrole.Tag{Key: "k" + strings.Repeat("x", i), Value: "v"}
	}
	for _, tc := range []struct {
		name string
		tags []awsrole.Tag
		want string // "" for none
	}{
		{"none", nil, ""},
		{"a stack path", []awsrole.Tag{{"writ:stack", "services/api-gw/prod_1"}}, ""},
		{"every allowed punctuation", []awsrole.Tag{{"a_.:/=+-@", "_.:/=+-@ x"}}, ""},
		{"letters and digits of any script", []awsrole.Tag{{"writ:stack", "données/東京/٣"}}, ""},
		{"an empty value", []awsrole.Tag{{"writ:plan", ""}}, ""},
		{"a value of 256 characters", []awsrole.Tag{{"k", strings.Repeat("é", 256)}}, ""},
		{"a key of 128 characters", []awsrole.Tag{{strings.Repeat("k", 128), "v"}}, ""},
		{"50 tags", many[:50], ""},
		{"51 tags", many, "51 session tags"},
		{"an empty key", []awsrole.Tag{{"", "v"}}, "empty key"},
		{"a key of 129 characters", []awsrole.Tag{{strings.Repeat("k", 129), "v"}}, "key of 129 characters"},
		{"a value of 257 characters", []awsrole.Tag{{"k", strings.Repeat("v", 257)}}, "value of 257 characters"},
		{"an aws: key", []awsrole.Tag{{"AWS:stack", "v"}}, "starts with aws:"},
		{"a value with #", []awsrole.Tag{{"writ:stack", "app#1"}}, "value with a character"},
		{"a value with a comma", []awsrole.Tag{{"writ:stack", "a,b"}}, "value with a character"},
		{"a value with a tab", []awsrole.Tag{{"writ:stack", "a\tb"}}, "value with a character"},
		{"a key with *", []awsrole.Tag{{"writ:*", "v"}}, "key with a character"},
		{"a value not UTF-8", []awsrole.Tag{{"writ:stack", "a\xffb"}}, "not UTF-8"},
		{"keys that differ in case", []awsrole.Tag{{"writ:stack", "a"}, {"Writ:Stack", "b"}}, "has the key of tag writ:stack"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := awsrole.CheckTags(tc.tags)
			if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
				t.Fatalf("CheckTags = %v, want %q", err, tc.want)
			}
		})
	}
}

// A run's tags reach every AssumeRole of its session, the refreshes too,
// and tags STS would refuse fail Start before STS is asked.
func TestBrokerTags(t *testing.T) {
	clk := &clock{t: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
	fa := &fakeAssumer{now: clk.now, life: 15 * time.Minute}
	b, err := awsrole.NewBroker(awsrole.BrokerOptions{Assumer: fa, Now: clk.now})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	tags := []awsrole.Tag{{"writ:stack", "app"}, {"writ:env", "prod"}, {"writ:run-kind", "plan"}}
	sess := awsrole.Session{Role: "arn:aws:iam::222222222222:role/writ-plan", Name: "writ-ci-RUN1", Duration: 15 * time.Minute, Tags: tags}
	run, err := b.Start(context.Background(), sess)
	if err != nil {
		t.Fatal(err)
	}
	defer run.End()
	clk.add(6 * time.Minute)
	if status, _ := fetch(t, b.URL(), token(run)); status != 200 {
		t.Fatalf("refresh: %d", status)
	}
	if len(fa.calls) != 2 || !reflect.DeepEqual(fa.calls[1].Tags, tags) {
		t.Fatalf("the refresh assumed %+v, want the run's tags again", fa.calls)
	}
	if _, err := b.Start(context.Background(), awsrole.Session{Role: sess.Role, Name: "writ-ci-RUN2", Duration: 15 * time.Minute,
		Tags: []awsrole.Tag{{"writ:stack", "app,web"}}}); err == nil || len(fa.calls) != 2 {
		t.Fatalf("a refused tag: %v, and %d calls", err, len(fa.calls))
	}
}

func token(r *awsrole.Run) string {
	return strings.TrimPrefix(r.Env()[1], "AWS_CONTAINER_AUTHORIZATION_TOKEN=")
}

// sdkClient fetches credentials as the AWS SDK for Go caches container
// credentials: again when the ones it holds have 5 minutes or less left.
type sdkClient struct {
	t        *testing.T
	url, tok string
	held     time.Time
	fetches  int
}

func (c *sdkClient) creds(now time.Time) time.Time {
	c.t.Helper()
	if c.held.Sub(now) > 5*time.Minute {
		return c.held
	}
	status, doc := fetch(c.t, c.url, c.tok)
	if status != 200 {
		c.t.Fatalf("at %s: %d %v", now, status, doc)
	}
	exp, err := time.Parse(time.RFC3339, doc["Expiration"])
	if err != nil {
		c.t.Fatal(err)
	}
	c.held = exp
	c.fetches++
	return exp
}

// A run that outlasts its session, as an apply of an hour under the
// default 15 minute session, holds valid credentials at every moment: the
// broker assumes the role again when the credentials have 10 minutes
// left, so the SDK never holds credentials within its 5 minute window,
// and the role is not assumed at each fetch.
func TestBrokerRunLongerThanSession(t *testing.T) {
	for _, tc := range []struct {
		name          string
		session, run  time.Duration
		maxAssumes    int
		refreshBefore time.Duration
	}{
		{"an apply of an hour, sessions of 15m", 15 * time.Minute, time.Hour, 8, 10 * time.Minute},
		{"a plan of 30m, sessions of 15m", 15 * time.Minute, 30 * time.Minute, 4, 10 * time.Minute},
		{"an apply of 3h, sessions of 1h", time.Hour, 3 * time.Hour, 5, 15 * time.Minute},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clk := &clock{t: time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)}
			fa := &fakeAssumer{now: clk.now, life: tc.session}
			b, err := awsrole.NewBroker(awsrole.BrokerOptions{Assumer: fa, Now: clk.now})
			if err != nil {
				t.Fatal(err)
			}
			defer b.Close()
			run, err := b.Start(context.Background(), awsrole.Session{Role: "arn:aws:iam::222222222222:role/writ-apply", Name: "writ-ci-RUN1", Duration: tc.session})
			if err != nil {
				t.Fatal(err)
			}
			defer run.End()
			sdk := &sdkClient{t: t, url: b.URL(), tok: token(run)}
			for at := time.Duration(0); at <= tc.run; at += 30 * time.Second {
				now := clk.now()
				if exp := sdk.creds(now); exp.Sub(now) <= 5*time.Minute {
					t.Fatalf("%s into the run the SDK holds credentials with %s left", at, exp.Sub(now))
				}
				clk.add(30 * time.Second)
			}
			if n := len(fa.calls); n > tc.maxAssumes || n < int(tc.run/tc.session) {
				t.Fatalf("the run assumed the role %d times, want from %d to %d", n, int(tc.run/tc.session), tc.maxAssumes)
			}
			// Credentials with just more than refreshBefore left are
			// served as they are; at refreshBefore they are new.
			fresh := sdk.held
			clk.add(fresh.Sub(clk.now()) - tc.refreshBefore - time.Second)
			if _, doc := fetch(t, b.URL(), token(run)); doc["Expiration"] != fresh.Format(time.RFC3339) {
				t.Fatalf("with %s left: %v, want the same credentials", tc.refreshBefore+time.Second, doc)
			}
			clk.add(time.Second)
			if _, doc := fetch(t, b.URL(), token(run)); doc["Expiration"] == fresh.Format(time.RFC3339) {
				t.Fatalf("with %s left: %v, want new credentials", tc.refreshBefore, doc)
			}
		})
	}
}
