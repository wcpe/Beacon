package top.wcpe.beacon.e2e;

import java.io.File;
import java.io.IOException;
import java.io.InputStream;
import java.net.URL;
import java.net.URLClassLoader;
import java.util.Arrays;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.Properties;
import java.util.jar.JarFile;
import org.junit.jupiter.api.Test;
import org.objectweb.asm.ClassReader;
import org.objectweb.asm.ClassWriter;
import org.objectweb.asm.Opcodes;
import org.objectweb.asm.commons.ClassRemapper;
import org.objectweb.asm.commons.Remapper;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertNotNull;

/** 只允许成品包和对应 Kotlin 运行库参与链接，隔离测试进程里的 HTTP 与序列化依赖。 */
class AgentRuntimeJarTest {
    private static final String ROOT = "top.wcpe.beacon.agent.";

    @Test
    void bothRuntimeVariantsCanExecuteCodecAndTransport() throws Exception {
        for (String platform : Arrays.asList("bukkit", "bungee", "velocity")) {
            for (String mode : Arrays.asList("shared", "embedded")) {
                String path = System.getProperty("beacon." + platform + "." + mode);
                assertNotNull(path, platform + "/" + mode);
                verify(new File(path), mode);
            }
        }
    }

    private void verify(File artifact, String mode) throws Exception {
        Properties meta = new Properties();
        try (JarFile jar = new JarFile(artifact);
             InputStream in = jar.getInputStream(jar.getJarEntry("META-INF/taboolib/version.properties"))) {
            meta.load(in);
            assertFalse(jar.stream().anyMatch(entry -> entry.getName().endsWith("/jvm/functions/Function1.class")));
        }
        boolean shared = "shared".equals(mode);
        assertEquals(shared, "shared".equals(meta.getProperty("kotlin-relocation")));
        String prefix = shared ? "taboolib.kotlin" : "kotlin" + meta.getProperty("kotlin").replace(".", "");
        try (RuntimeLoader loader = new RuntimeLoader(artifact, prefix)) {
            Object codec = loader.loadClass(ROOT + "adapters.KotlinxJsonCodec").getConstructor().newInstance();
            Map<String, Object> payload = new LinkedHashMap<>();
            payload.put("message", "代理握手");
            payload.put("ids", Arrays.asList(3L, 5L));
            payload.put("ready", true);
            payload.put("empty", null);
            String text = (String) codec.getClass().getMethod("encode", Object.class).invoke(codec, payload);
            assertEquals(payload, codec.getClass().getMethod("decode", String.class).invoke(codec, text));
            loader.loadClass(ROOT + "adapters.OkHttpTransport").getConstructor().newInstance();
            Object buffer = loader.loadClass(ROOT + "lib.okio.Buffer").getConstructor().newInstance();
            buffer.getClass().getMethod("writeUtf8", String.class).invoke(buffer, text);
            assertEquals(text, buffer.getClass().getMethod("readUtf8").invoke(buffer));
        }
    }

    /** 每次创建全新命名空间；平台侧只提供重定位后的 Kotlin 标准库。 */
    private static final class RuntimeLoader extends URLClassLoader {
        private final String prefix;

        RuntimeLoader(File artifact, String prefix) throws IOException {
            super(new URL[]{artifact.toURI().toURL()}, ClassLoader.getSystemClassLoader().getParent());
            this.prefix = prefix;
        }

        @Override
        protected Class<?> findClass(String name) throws ClassNotFoundException {
            if (!name.startsWith(prefix + ".")) {
                return super.findClass(name);
            }
            String resource = "/kotlin" + name.substring(prefix.length()).replace('.', '/') + ".class";
            try (InputStream in = kotlin.Unit.class.getResourceAsStream(resource)) {
                if (in == null) {
                    throw new ClassNotFoundException(name);
                }
                ClassWriter out = new ClassWriter(0);
                Remapper namespaces = new Remapper(Opcodes.ASM9) {
                    @Override
                    public String map(String path) {
                        return path.startsWith("kotlin/") ? prefix.replace('.', '/') + path.substring(6) : path;
                    }
                };
                new ClassReader(in).accept(new ClassRemapper(out, namespaces), 0);
                byte[] bytes = out.toByteArray();
                return defineClass(name, bytes, 0, bytes.length);
            } catch (IOException e) {
                throw new ClassNotFoundException(name, e);
            }
        }
    }
}
