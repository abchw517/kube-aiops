package kubernetes

import (
	"context"
	"errors"
	"io"
	"strconv"
)

var ErrJavaHeapHelperMissing = errors.New("debug image is missing the heap snapshot helper")

func (c *Client) JavaHeapFile(ctx context.Context, namespace, pod, debug string, pid int, start uint64, action, path, token string, out io.Writer) error {
	if !validJavaAttachTarget(namespace, pod, debug, pid, minJavaRuntimePort) || start == 0 ||
		(action != "prepare" && action != "stat" && action != "read") {
		return errors.New("invalid heap file operation")
	}
	if token == "" {
		token = "-"
	}
	const helper = `[ -r /opt/kube-aiops/io/kubeaiops/arthas/KubeAIOpsHeapFile.class ] || exit 78
exec java -Xint -Xmx32m -cp /opt/kube-aiops io.kubeaiops.arthas.KubeAIOpsHeapFile "$@"`
	args := []string{"/bin/sh", "-c", helper, "heap-file", action, strconv.Itoa(pid), strconv.FormatUint(start, 10), path, token}
	err := c.execWebSocket(ctx, namespace, pod, debug, args, out, io.Discard)
	var code javaExecExitCode
	if errors.As(err, &code) && code == 78 {
		return ErrJavaHeapHelperMissing
	}
	return err
}
