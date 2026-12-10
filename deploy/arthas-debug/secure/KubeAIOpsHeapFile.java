package io.kubeaiops.arthas;

import java.io.IOException;
import java.io.OutputStream;
import java.nio.ByteBuffer;
import java.nio.channels.SeekableByteChannel;
import java.nio.charset.StandardCharsets;
import java.nio.file.*;
import java.nio.file.attribute.BasicFileAttributeView;
import java.nio.file.attribute.BasicFileAttributes;
import java.security.MessageDigest;
import java.util.Arrays;
import java.util.Base64;
import java.util.HashSet;
import java.util.Set;
import java.util.regex.Pattern;

public final class KubeAIOpsHeapFile {
    private static final Pattern PATH = Pattern.compile(
        "^/(?:[A-Za-z0-9_-][A-Za-z0-9._-]*/)*[A-Za-z0-9_-][A-Za-z0-9._-]*\\.hprof$");
    private static final byte[] HPROF = "JAVA PROFILE ".getBytes(StandardCharsets.US_ASCII);

    private KubeAIOpsHeapFile() {}

    public static void main(String[] args) {
        try {
            if (args.length != 5 || !args[1].matches("[1-9][0-9]{0,9}")
                || !args[2].matches("[1-9][0-9]{0,19}")
                || args[3].length() > 240 || !PATH.matcher(args[3]).matches()) {
                throw new IOException();
            }
            Path proc = Paths.get("/proc", args[1]);
            verifyStart(proc, args[2]);
            try (DirectoryStream<Path> root = Files.newDirectoryStream(proc.resolve("root"))) {
                verifyStart(proc, args[2]);
                if (!(root instanceof SecureDirectoryStream)) {
                    throw new IOException();
                }
                visit((SecureDirectoryStream<Path>) root, Paths.get(args[3].substring(1)), 0, args[0], args[4]);
            }
        } catch (Exception error) {
            System.exit(2);
        }
    }

    private static void verifyStart(Path proc, String start) throws IOException {
        String stat = new String(Files.readAllBytes(proc.resolve("stat")), StandardCharsets.UTF_8);
        int end = stat.lastIndexOf(')');
        if (end < 0) {
            throw new IOException();
        }
        String[] fields = stat.substring(end + 1).trim().split("\\s+");
        if (fields.length <= 19 || !fields[19].equals(start)) {
            throw new IOException();
        }
    }

    private static void visit(SecureDirectoryStream<Path> dir, Path path, int index, String action, String expected)
        throws Exception {
        Path part = path.getName(index);
        if (index + 1 < path.getNameCount()) {
            try (SecureDirectoryStream<Path> next = dir.newDirectoryStream(part, LinkOption.NOFOLLOW_LINKS)) {
                visit(next, path, index + 1, action, expected);
            }
            return;
        }
        BasicFileAttributeView view = dir.getFileAttributeView(part, BasicFileAttributeView.class, LinkOption.NOFOLLOW_LINKS);
        if ("prepare".equals(action)) {
            try {
                view.readAttributes();
            } catch (NoSuchFileException absent) {
                return;
            }
            throw new IOException();
        }
        BasicFileAttributes attrs = view.readAttributes();
        if (!attrs.isRegularFile() || attrs.fileKey() == null || attrs.size() < HPROF.length) {
            throw new IOException();
        }
        String token = token(attrs);
        if ("read".equals(action) && !token.equals(expected)) {
            throw new IOException();
        }

        Set<OpenOption> options = new HashSet<>();
        options.add(StandardOpenOption.READ);
        options.add(LinkOption.NOFOLLOW_LINKS);
        try (SeekableByteChannel channel = dir.newByteChannel(part, options)) {
            if (!token.equals(token(view.readAttributes())) || channel.size() != attrs.size()) {
                throw new IOException();
            }
            ByteBuffer prefix = ByteBuffer.allocate(HPROF.length);
            while (prefix.hasRemaining()) {
                if (channel.read(prefix) <= 0) {
                    throw new IOException();
                }
            }
            if (!Arrays.equals(prefix.array(), HPROF)) {
                throw new IOException();
            }
            if ("stat".equals(action)) {
                System.out.println(attrs.size() + " " + token);
            } else if ("read".equals(action)) {
                channel.position(0);
                write(channel, attrs.size());
            } else {
                throw new IOException();
            }
        }
    }

    private static void write(SeekableByteChannel channel, long remaining) throws IOException {
        ByteBuffer buffer = ByteBuffer.allocate(32768);
        OutputStream output = System.out;
        while (remaining > 0) {
            buffer.clear();
            buffer.limit((int) Math.min(buffer.capacity(), remaining));
            int count = channel.read(buffer);
            if (count <= 0) {
                throw new IOException();
            }
            output.write(buffer.array(), 0, count);
            remaining -= count;
        }
        output.flush();
        if (System.out.checkError()) {
            throw new IOException();
        }
    }

    private static String token(BasicFileAttributes attrs) throws Exception {
        String key = attrs.fileKey() + ":" + attrs.size() + ":" + attrs.lastModifiedTime();
        return Base64.getUrlEncoder().withoutPadding().encodeToString(
            MessageDigest.getInstance("SHA-256").digest(key.getBytes(StandardCharsets.UTF_8)));
    }
}
