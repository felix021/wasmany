import java.io.ByteArrayOutputStream;
import java.io.DataOutputStream;
import java.nio.ByteBuffer;
import java.nio.CharBuffer;
import java.nio.charset.Charset;
import java.nio.file.Files;
import java.nio.file.Path;

// Generate from the standard GBK and GB2312 charsets shipped by OpenJDK 21.
// No external mapping download is required.
class GenerateGBTables {
    record Mapping(int[] characters, byte[] unmappable) {}

    private static Mapping read(String name) throws Exception {
        var decoder = Charset.forName(name).newDecoder();
        var encoder = Charset.forName(name).newEncoder();
        int[] characters = new int[65536];
        int[] reverse = new int[65536];
        byte[] unmappable = new byte[128 * 128 / 8];
        var bytes = ByteBuffer.allocate(2);
        var chars = CharBuffer.allocate(2);
        for (int a = 128; a < 256; a++) {
            for (int b = 0; b < 256; b++) {
                bytes.clear().put((byte)a).put((byte)b).flip();
                chars.clear();
                var result = decoder.reset().decode(bytes, chars, true);
                int pair = a << 8 | b;
                if (result.isUnderflow() && bytes.position() == 2 && chars.position() == 1) {
                    int ch = chars.get(0);
                    if (ch < 128 || reverse[ch] != 0)
                        throw new IllegalStateException("non-canonical pair " + Integer.toHexString(pair));
                    characters[pair] = ch;
                    reverse[ch] = pair;
                } else if (result.isUnmappable() && result.length() == 2 && b >= 128) {
                    int bit = (a - 128) * 128 + b - 128;
                    unmappable[bit / 8] |= 1 << (bit % 8);
                } else if (!result.isMalformed() || result.length() != 1) {
                    throw new IllegalStateException(name + " unsupported result " + result + " at " +
                        Integer.toHexString(pair));
                }
            }
        }
        for (int ch = 128; ch < 65536; ch++) {
            int pair = 0;
            if (encoder.canEncode((char)ch)) {
                chars.clear().put((char)ch).flip();
                var encoded = encoder.encode(chars);
                if (encoded.remaining() != 2)
                    throw new IllegalStateException("unexpected standalone byte for " + Integer.toHexString(ch));
                pair = encoded.getShort() & 65535;
            }
            if (pair != reverse[ch])
                throw new IllegalStateException("non-reversible mapping for " + Integer.toHexString(ch));
        }
        return new Mapping(characters, unmappable);
    }

    public static void main(String[] args) throws Exception {
        var gbk = read("GBK");
        var gb2312 = read("GB2312");
        var buffer = new ByteArrayOutputStream();
        var data = new DataOutputStream(buffer);
        for (int a = 128; a < 256; a++) {
            for (int b = 0; b < 256; b++) {
                int ch = gbk.characters()[a << 8 | b];
                boolean assigned = a >= 0x81 && a <= 0xfe && b >= 0x40 && b <= 0xfe && b != 0x7f;
                if ((ch != 0) != assigned)
                    throw new IllegalStateException("unexpected GBK table geometry");
                if (assigned)
                    data.writeShort(ch);
                if (b >= 128) {
                    int bit = (a - 128) * 128 + b - 128;
                    boolean unmappable = (gbk.unmappable()[bit / 8] & 1 << (bit % 8)) != 0;
                    if (unmappable != (a >= 0x81 && a <= 0xfe && b == 0xff))
                        throw new IllegalStateException("unexpected GBK error classification");
                }
            }
        }
        byte[] common = new byte[(94 * 94 + 7) / 8];
        for (int a = 128; a < 256; a++) {
            for (int b = 0; b < 256; b++) {
                int pair = a << 8 | b;
                int ch = gb2312.characters()[pair];
                if (ch == 0)
                    continue;
                if (a < 0xa1 || a > 0xfe || b < 0xa1 || b > 0xfe)
                    throw new IllegalStateException("unexpected GB2312 table geometry");
                int expected = switch (pair) {
                    case 0xa1a4 -> 0x30fb;
                    case 0xa1aa -> 0x2015;
                    default -> gbk.characters()[pair];
                };
                if (ch != expected)
                    throw new IllegalStateException("new GB2312 override " + Integer.toHexString(pair));
                int bit = (a - 0xa1) * 94 + b - 0xa1;
                common[bit / 8] |= 1 << (bit % 8);
            }
        }
        data.write(common);
        data.write(gb2312.unmappable());
        Files.write(Path.of(args[0]), buffer.toByteArray());
    }
}
