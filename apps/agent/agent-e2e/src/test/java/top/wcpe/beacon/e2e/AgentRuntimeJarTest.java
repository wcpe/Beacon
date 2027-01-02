package top.wcpe.beacon.e2e;

import com.sun.net.httpserver.HttpServer;
import java.io.File;
import java.io.InputStream;
import java.lang.annotation.Annotation;
import java.net.InetSocketAddress;
import java.net.URL;
import java.net.URLClassLoader;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Properties;
import java.util.Set;
import java.util.jar.JarFile;
import me.lucko.jarrelocator.JarRelocator;
import org.junit.jupiter.api.DynamicTest;
import org.junit.jupiter.api.TestFactory;
import org.junit.jupiter.api.io.TempDir;

import static org.junit.jupiter.api.Assertions.*;

/** 直接读取成品注解。只给精简包提供动态依赖，避免测试进程的类路径掩盖缺包或签名冲突。 */
class AgentRuntimeJarTest {
    private static final String ROOT = "top.wcpe.beacon.agent.";
    @TempDir Path temp;

    @TestFactory
    List<DynamicTest> runtimeVariants() {
        List<DynamicTest> tests = new ArrayList<>();
        for (String platform : Arrays.asList("bukkit", "bungee", "velocity")) {
            for (String mode : Arrays.asList("shared", "embedded", "shared-with-deps", "standalone")) {
                String key = platform + "." + mode;
                tests.add(DynamicTest.dynamicTest(key, () -> verify(key, mode)));
            }
        }
        return tests;
    }

    private void verify(String key, String mode) throws Exception {
        File artifact = new File(System.getProperty("beacon." + key));
        boolean shared = mode.startsWith("shared");
        boolean bundled = mode.equals("standalone") || mode.equals("shared-with-deps");
        Properties meta = new Properties();
        try (JarFile jar = new JarFile(artifact);
             InputStream in = jar.getInputStream(jar.getJarEntry("META-INF/taboolib/version.properties"))) {
            meta.load(in);
            assertFalse(jar.stream().anyMatch(entry -> entry.getName().endsWith("/jvm/functions/Function1.class")));
            assertEquals(shared, "shared".equals(meta.getProperty("kotlin-relocation")));
            assertEquals(!shared, jar.getEntry("META-INF/taboolib/bundled.properties") != null);
            assertEquals(bundled, jar.stream().anyMatch(e -> e.getName().startsWith("top/wcpe/beacon/agent/lib/")));
        }
        String kotlin = shared ? "taboolib.kotlin." : "kotlin" + meta.getProperty("kotlin").replaceAll("[._-]", "") + ".";
        List<URL> urls = new ArrayList<>();
        urls.add(artifact.toURI().toURL());
        if (shared) urls.add(source(Class.forName("taboolib.common.env.RuntimeDependencies")));
        File stdlib = new File(source(kotlin.Unit.class).toURI());
        urls.add(relocate(key + "-stdlib", stdlib, Collections.singletonMap("kotlin.", kotlin)));
        try (URLClassLoader reader = isolated(urls)) {
            Class<?> anchor = reader.loadClass(ROOT + "AgentRuntimeLibraries");
            String env = (shared ? "" : ROOT) + "taboolib.common.env.";
            Annotation dependencies = anchor.getAnnotation(reader.loadClass(env + "RuntimeDependencies").asSubclass(Annotation.class));
            assertNotNull(dependencies);
            Annotation[] entries = (Annotation[]) property(dependencies, "value");
            assertEquals(4, entries.length);
            Set<String> expected = new HashSet<>(Arrays.asList(System.getProperty("beacon.runtime.coordinates").split(",")));
            for (Annotation entry : entries) {
                String coordinate = unescape((String) property(entry, "value"));
                String probe = unescape((String) property(entry, "test"));
                assertTrue(expected.remove(coordinate), coordinate);
                assertEquals(false, property(entry, "transitive"));
                assertEquals(bundled, reader.getResource(probe.replace('.', '/') + ".class") != null, probe);
                Map<String, String> rules = new LinkedHashMap<>();
                String[] pairs = (String[]) property(entry, "relocate");
                for (int i = 0; i < pairs.length; i += 2) {
                    rules.put(unescape(pairs[i]), unescape(pairs[i + 1]));
                }
                assertEquals(kotlin, rules.get("kotlin."));
                if (!bundled) {
                    File library = sample(coordinate);
                    urls.add(relocate(key + "-" + library.getName(), library, rules));
                }
            }
            assertTrue(expected.isEmpty());
        }
        try (URLClassLoader loader = isolated(urls)) {
            exercise(loader);
        }
    }

    private static Object property(Annotation entry, String field) throws Exception {
        return entry.annotationType().getMethod(field).invoke(entry);
    }

    private static String unescape(String value) {
        return value.startsWith("!") ? value.substring(1) : value;
    }

    private static File sample(String coordinate) {
        String[] parts = coordinate.split(":");
        String filename = parts[1] + "-" + parts[2] + ".jar";
        for (String path : System.getProperty("beacon.runtime.files").split(File.pathSeparator)) {
            File file = new File(path);
            if (file.getName().equals(filename)) return file;
        }
        throw new AssertionError("没有为注解解析依赖 " + coordinate);
    }

    private static URL source(Class<?> type) {
        return type.getProtectionDomain().getCodeSource().getLocation();
    }

    private static URLClassLoader isolated(List<URL> urls) {
        return new URLClassLoader(urls.toArray(new URL[0]), ClassLoader.getSystemClassLoader().getParent());
    }

    private URL relocate(String name, File library, Map<String, String> rules) throws Exception {
        File target = temp.resolve(name + ".jar").toFile();
        new JarRelocator(library, target, rules).run();
        return target.toURI().toURL();
    }

    private static void exercise(ClassLoader loader) throws Exception {
        Object codec = loader.loadClass(ROOT + "adapters.KotlinxJsonCodec").getConstructor().newInstance();
        Map<String, Object> payload = new LinkedHashMap<>();
        payload.put("message", "代理握手");
        payload.put("ids", Arrays.asList(3L, 5L));
        payload.put("ready", true);
        payload.put("empty", null);
        String text = (String) codec.getClass().getMethod("encode", Object.class).invoke(codec, payload);
        assertEquals(payload, codec.getClass().getMethod("decode", String.class).invoke(codec, text));
        Object buffer = loader.loadClass(ROOT + "lib.okio.Buffer").getConstructor().newInstance();
        buffer.getClass().getMethod("writeUtf8", String.class).invoke(buffer, text);
        assertEquals(text, buffer.getClass().getMethod("readUtf8").invoke(buffer));
        assertEquals(text, post(loader, text));
    }

    private static String post(ClassLoader loader, String text) throws Exception {
        HttpServer server = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 0);
        server.createContext("/echo", exchange -> {
            try {
                exchange.sendResponseHeaders(200, 0);
                byte[] bytes = new byte[4096];
                int n;
                while ((n = exchange.getRequestBody().read(bytes)) != -1) exchange.getResponseBody().write(bytes, 0, n);
            } finally {
                exchange.close();
            }
        });
        server.start();
        try {
            Object client = loader.loadClass(ROOT + "adapters.OkHttpTransport").getConstructor().newInstance();
            Class<?> request = loader.loadClass(ROOT + "core.transport.HttpRequest");
            Class<?> cancellation = loader.loadClass(ROOT + "core.transport.HttpCancellation");
            String url = "http://127.0.0.1:" + server.getAddress().getPort() + "/echo";
            Object post = request.getConstructor(String.class, String.class, Map.class, String.class, long.class, cancellation)
                    .newInstance("POST", url, Collections.emptyMap(), text, 5000L, null);
            Object response = client.getClass().getMethod("execute", request).invoke(client, post);
            return (String) response.getClass().getMethod("getBody").invoke(response);
        } finally {
            server.stop(0);
        }
    }
}
