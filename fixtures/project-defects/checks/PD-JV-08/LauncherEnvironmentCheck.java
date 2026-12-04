package org.apache.hertzbeat.collector.runtime.otel;

import java.nio.file.Path;
import java.util.HashMap;
import java.util.Map;

// Builds the runtime's process with the launcher, passing values for keys that the collector process
// itself already has in its environment (set by the check's runner), and reports which value the child
// process would get for each key.
public class LauncherEnvironmentCheck {
    public static void main(String[] args) {
        String[] keys = {"HERTZBEAT_COLLECTOR_ID", "HERTZBEAT_OTEL_HEALTH_PORT"};
        for (String key : keys) {
            if (System.getenv(key) == null) {
                System.out.println("SETUP PROBLEM: the runner did not set " + key);
                System.exit(2);
            }
        }
        Map<String, String> wanted = new HashMap<>();
        wanted.put("HERTZBEAT_COLLECTOR_ID", "collector-7");
        wanted.put("HERTZBEAT_OTEL_HEALTH_PORT", "13133");
        wanted.put("PD_CHECK_ONLY_IN_MAP", "present");

        Path base = Path.of(System.getProperty("java.io.tmpdir"));
        ProcessBuilder builder = new OtelRuntimeProcessLauncher().processBuilder(base.resolve("otelcol"),
                base.resolve("config.yaml"), base.resolve("work"), base.resolve("logs/runtime.log"), wanted, false);

        boolean bad = false;
        for (Map.Entry<String, String> entry : wanted.entrySet()) {
            String got = builder.environment().get(entry.getKey());
            System.out.println(entry.getKey() + ": wanted " + entry.getValue() + ", child gets " + got);
            if (!entry.getValue().equals(got)) {
                bad = true;
            }
        }
        if (bad) {
            System.out.println("INHERITED VALUE KEPT: the child process would not see the values the launcher was given");
            System.exit(1);
        }
        System.out.println("ok: every value given to the launcher reaches the child process");
    }
}
