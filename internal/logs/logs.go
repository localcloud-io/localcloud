// SPDX-FileCopyrightText: 2026 Blair Hamilton
// SPDX-License-Identifier: Apache-2.0

// Package logs prints what a cloud's workloads log, read through the
// session: the pods (on Kubernetes) or containers (on Docker) that carry
// localcloud's owner label, which every pack puts on what it runs.
package logs

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"

	"github.com/blairham/cluster-providers/cluster"
	"github.com/blairham/stack-spec/engine"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// Options choose what to print.
type Options struct {
	// Owner is the owner label's value: what to read the logs of.
	Owner string
	// Tail is how many recent lines of each workload; zero means all.
	Tail int
	// Follow keeps printing until ctx ends.
	Follow bool
}

// ErrNone reports a session with no workload of localcloud's on it.
var ErrNone = errors.New("nothing of localcloud's is running there")

// Print writes the logs of s's workloads to w, each line prefixed with the
// workload's name when there is more than one.
func Print(ctx context.Context, s cluster.Session, o Options, w io.Writer) error {
	var streams []stream
	var err error
	switch engine.KindOf(s) {
	case engine.SessionDocker:
		ds, ok := s.(engine.DockerSession)
		if !ok {
			return errors.New("logs: a docker session without a Docker endpoint")
		}
		ep, derr := ds.Docker(ctx)
		if derr != nil {
			return fmt.Errorf("logs: the session's Docker endpoint: %w", derr)
		}
		streams, err = dockerStreams(ctx, ep, o)
	case engine.SessionKubernetes:
		streams, err = kubeStreams(ctx, s, o)
	default:
		return fmt.Errorf("logs: a %s session", engine.KindOf(s))
	}
	if err != nil {
		return err
	}
	if len(streams) == 0 {
		return ErrNone
	}
	return copyAll(streams, w)
}

// stream is one workload's log.
type stream struct {
	r    io.ReadCloser
	name string
}

// copyAll copies every stream to w line by line, prefixing names when
// there is more than one, and closes them.
func copyAll(streams []stream, w io.Writer) error {
	slices.SortFunc(streams, func(a, b stream) int { return strings.Compare(a.name, b.name) })
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		errs = make([]error, len(streams))
	)
	for i, st := range streams {
		prefix := ""
		if len(streams) > 1 {
			prefix = st.name + " | "
		}
		wg.Go(func() {
			defer st.r.Close() //nolint:errcheck // read-only
			sc := bufio.NewScanner(st.r)
			sc.Buffer(make([]byte, 64*1024), 1024*1024)
			for sc.Scan() {
				mu.Lock()
				_, err := fmt.Fprintf(w, "%s%s\n", prefix, sc.Text())
				mu.Unlock()
				if err != nil {
					errs[i] = err
					return
				}
			}
			if err := sc.Err(); err != nil && !errors.Is(err, context.Canceled) {
				errs[i] = fmt.Errorf("%s: %w", st.name, err)
			}
		})
	}
	wg.Wait()
	return errors.Join(errs...)
}

// kubeStreams opens the logs of every container of the pods carrying the
// owner label, in every namespace.
func kubeStreams(ctx context.Context, s cluster.Session, o Options) ([]stream, error) {
	cfg, err := cluster.RESTConfig(ctx, s)
	if err != nil {
		return nil, err
	}
	c, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	pods, err := c.CoreV1().Pods(metav1.NamespaceAll).List(ctx, metav1.ListOptions{
		LabelSelector: cluster.OwnerLabel() + "=" + o.Owner,
	})
	if err != nil {
		return nil, fmt.Errorf("logs: listing pods: %w", err)
	}
	var out []stream
	for _, p := range pods.Items {
		for _, ctr := range p.Spec.Containers {
			opts := &corev1.PodLogOptions{Container: ctr.Name, Follow: o.Follow}
			if o.Tail > 0 {
				tail := int64(o.Tail)
				opts.TailLines = &tail
			}
			r, err := c.CoreV1().Pods(p.Namespace).GetLogs(p.Name, opts).Stream(ctx)
			if err != nil {
				for _, st := range out {
					_ = st.r.Close() //nolint:errcheck // giving up
				}
				return nil, fmt.Errorf("logs: %s/%s: %w", p.Namespace, p.Name, err)
			}
			name := p.Namespace + "/" + p.Name
			if len(p.Spec.Containers) > 1 {
				name += "/" + ctr.Name
			}
			out = append(out, stream{name: name, r: r})
		}
	}
	return out, nil
}
