package io.kubeaiops.arthas;

import com.taobao.arthas.agent.ArthasClassloader;
import com.taobao.arthas.agent334.AgentBootstrap;
import java.io.File;
import java.lang.instrument.Instrumentation;
import java.lang.reflect.Field;
import java.lang.reflect.Method;
import java.net.URL;
import java.net.URLDecoder;
import java.util.HashMap;
import java.util.Map;
import java.util.Timer;
import java.util.TimerTask;

/** Installs a local authenticated Arthas server with a target-JVM lifetime. */
public final class KubeAIOpsAgent {
    private static final String CORE = "com.taobao.arthas.core.";
    private static final String DISABLED =
        "ognl,redefine,retransform,mc,heapdump,dump,vmtool,profiler,watch,tt,trace,monitor,sysprop,sysenv,options";

    private KubeAIOpsAgent() {}

    public static void agentmain(String arg, Instrumentation inst) throws Exception {
        synchronized (AgentBootstrap.class) {
            if (hasExistingAgent()) {
                throw new IllegalStateException("An Arthas agent is already active");
            }
            int split = arg.indexOf(';');
            if (split < 1) {
                throw new IllegalArgumentException("Missing Arthas configuration");
            }
            File core = new File(URLDecoder.decode(arg.substring(0, split), "UTF-8")).getCanonicalFile();
            if (!core.isFile() || !core.getName().equals("arthas-core.jar")) {
                throw new IllegalArgumentException("Invalid Arthas runtime");
            }
            ArthasClassloader loader = new ArthasClassloader(new URL[] {core.toURI().toURL()});
            try {
                bind(loader, core, arg.substring(split), inst);
            } catch (Exception failure) {
                loader.close();
                // Attach errors and application logs must not carry agent arguments.
                throw new IllegalStateException("Secure Arthas startup failed");
            }
        }
    }

    private static boolean hasExistingAgent() throws Exception {
        try {
            Class<?> spy = Class.forName("java.arthas.SpyAPI", false, null);
            return Boolean.TRUE.equals(spy.getMethod("isInited").invoke(null));
        } catch (ClassNotFoundException absent) {
            return false;
        }
    }

    private static void bind(ArthasClassloader loader, File core, String args, Instrumentation inst) throws Exception {
        Class<?> codec = loader.loadClass(CORE + "config.FeatureCodec");
        Map<?, ?> parsed = (Map<?, ?>) codec.getMethod("toMap", String.class)
            .invoke(codec.getField("DEFAULT_COMMANDLINE_CODEC").get(null), URLDecoder.decode(args, "UTF-8"));
        String password = (String) parsed.get("password");
        int port = Integer.parseInt((String) parsed.get("telnetPort"));
        long deadline = Long.parseLong((String) parsed.get("agentId"));
        long remaining = deadline - System.currentTimeMillis();
        if (password == null || !password.matches("[a-f0-9]{64}") || port < 30000 || port > 39999
            || remaining <= 0 || remaining > 1800000) {
            throw new IllegalArgumentException("Invalid secure Arthas session");
        }

        Class<?> environment = loader.loadClass(CORE + "env.ArthasEnvironment");
        environment.getMethod("isolateKubeAIOpsSession").invoke(null);
        Map<String, String> config = new HashMap<>();
        config.put("arthas.home", core.getParent());
        config.put("arthas.config.location", "/dev/null/arthas.properties");
        config.put("arthas.ip", "127.0.0.1");
        config.put("arthas.telnetPort", Integer.toString(port));
        config.put("arthas.httpPort", "-1");
        config.put("arthas.username", "kube-aiops");
        config.put("arthas.password", password);
        config.put("arthas.localConnectionNonAuth", "false");
        config.put("arthas.disabledCommands", DISABLED);
        config.put("arthas.sessionTimeout", "60");
        Class<?> type = loader.loadClass(CORE + "server.ArthasBootstrap");
        Object instance = type.getMethod("getInstance", Instrumentation.class, Map.class).invoke(null, inst, config);
        Method destroy = type.getMethod("destroy");
        Field timer = type.getDeclaredField("timer");
        timer.setAccessible(true);
        try {
            // Use Arthas's own lifecycle timer. An early stop cancels this task.
            ((Timer) timer.get(instance)).schedule(new TimerTask() {
                @Override
                public void run() {
                    try {
                        destroy.invoke(instance);
                    } catch (ReflectiveOperationException failure) {
                        System.err.println("Kube-AIOps could not complete Arthas expiry cleanup");
                    }
                }
            }, Math.max(0, deadline - System.currentTimeMillis()));
        } catch (RuntimeException failure) {
            destroy.invoke(instance);
            throw failure;
        }
    }
}
