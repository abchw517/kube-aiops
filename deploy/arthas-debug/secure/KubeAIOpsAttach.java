package io.kubeaiops.arthas;

import com.taobao.arthas.core.Arthas;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Paths;

/** Passes the password to Arthas in process memory, outside Exec and OS arguments. */
public final class KubeAIOpsAttach {
    public static void main(String[] args) throws Exception {
        if (args.length != 3 || !args[0].matches("[1-9][0-9]{0,9}") ||
            !args[1].matches("3[0-9]{4}") || !args[2].matches("[0-9]{13}")) {
            throw new IllegalArgumentException("Invalid secure Arthas attach parameters");
        }
        String password = new String(Files.readAllBytes(Paths.get("/tmp/kube-aiops-secure/password")),
                                     StandardCharsets.US_ASCII);
        if (!password.matches("[0-9a-f]{64}")) {
            throw new IllegalArgumentException("Invalid secure Arthas credential");
        }
        Arthas.main(new String[] {
            "-pid", args[0], "-core", "/opt/arthas/arthas-core.jar",
            "-agent", "/opt/arthas/arthas-secure-agent.jar", "-telnet-port", args[1],
            "-agent-id", args[2], "-password", password
        });
    }
}
