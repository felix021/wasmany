package org.example.loaderfiles;

import dalvik.system.DexClassLoader;
import java.io.BufferedOutputStream;
import java.io.File;
import java.io.FileOutputStream;
import java.io.RandomAccessFile;

public final class WriteProbe {
    public static int run(byte[] bytes, String path, int mode) throws Exception {
        File file = new File(path);
        if (mode == 0) {
            try (FileOutputStream out = new FileOutputStream(file)) {
                out.write(bytes);
            }
        } else if (mode == 1) {
            try (BufferedOutputStream out = new BufferedOutputStream(new FileOutputStream(file), 256)) {
                for (int i = 0; i < bytes.length; i += 63) {
                    out.write(bytes, i, Math.min(63, bytes.length - i));
                }
            }
        } else if (mode == 2) {
            try (RandomAccessFile out = new RandomAccessFile(file, "rw")) {
                out.seek(16);
                out.write(bytes, 16, bytes.length - 16);
                out.seek(0);
                out.write(bytes, 0, 16);
            }
        } else {
            try (FileOutputStream out = new FileOutputStream(file)) {
                out.write(bytes, 0, 8);
            }
            try (FileOutputStream out = new FileOutputStream(file, true)) {
                out.write(bytes, 8, bytes.length - 8);
            }
        }
        ClassLoader loader = new DexClassLoader(path, null, null, ClassLoader.getSystemClassLoader());
        Class<?> type = loader.loadClass("org.example.loaderfiles.Shared");
        return (Integer) type.getMethod("value").invoke(null);
    }
}
