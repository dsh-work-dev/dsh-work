// Patch only the art in a staged copy. The upstream motion, timing, window and
// transport code are untouched. Reject a changed upstream layout at build time.
import {readFileSync, writeFileSync} from 'node:fs';
import {join} from 'node:path';

function replaceRegion(source, start, end, replacement) {
  const begin = source.indexOf(start);
  const after = source.indexOf(end, begin + start.length);
  if (begin < 0 || after < 0 || begin !== source.lastIndexOf(start)) {
    throw Error('Review DSH animation artwork change at ' + start);
  }
  return source.slice(0, begin) + replacement + source.slice(after);
}

export function brand(root) {
  const {hotspot, path, width, height, glow} = JSON.parse(readFileSync(
    new URL('../../frontend/public/branding/agent-pointer.json', import.meta.url), 'utf8'));
  const bitmap = readFileSync(new URL('../../internal/animator/agent-pointer.png', import.meta.url));
  if (bitmap.readUInt32BE(16) !== width * 5 || bitmap.readUInt32BE(20) !== height * 5) {
    throw Error('Rebuild the native pointer with node scripts/generate-agent-pointer.mjs --native');
  }
  const png = bitmap.toString('base64');
  const {x,y} = hotspot;
  const file = name => join(root, name);
  const windows = file('windows/animator/FeedbackPointer.cs');
  let cs = readFileSync(windows, 'utf8');
  cs = replaceRegion(cs, 'private readonly Path rim', '/// Press glow', '');
  cs = replaceRegion(cs, 'Width = 24, Height = 24', ' };', 'Width = ' + width + ', Height = ' + height);
  cs = replaceRegion(cs, '/// Artwork fill and stroke', 'var transform = new TransformGroup();', `
    internal FeedbackPointer()
    {
        var bitmap = new BitmapImage();
        using (var stream = new MemoryStream(Convert.FromBase64String("${png}")))
        {
            bitmap.BeginInit();
            bitmap.CacheOption = BitmapCacheOption.OnLoad;
            bitmap.StreamSource = stream;
            bitmap.EndInit();
            bitmap.Freeze();
        }
        var whale = new Image { Source = bitmap, Width = ${width}, Height = ${height}, Stretch = Stretch.Fill };
        SetLeft(whale, -${x});
        SetTop(whale, -${y});
        glint.Data = Geometry.Parse("${path}");
        glint.RenderTransform = new TranslateTransform(-${x}, -${y});
        sheen.Transform = sweep;
        icon.Children.Add(whale);
        icon.Children.Add(glint);
        `);
  cs = replaceRegion(cs, 'void Swap(Brush', 'if (to != null)', '');
  cs = replaceRegion(cs, 'Swap(bright.Fill', 'glint.Fill = flash;', '');
  writeFileSync(windows, cs);

  const mac = file('macos/FeedbackPointer.swift');
  let swift = readFileSync(mac, 'utf8');
  swift = replaceRegion(swift, 'private static let box = CGRect', 'private static let auraImages', `
    private static let box = CGRect(x: -${x}, y: -${y}, width: ${width}, height: ${height})
    private static let whale = NSBitmapImageRep(data: Data(base64Encoded: "${png}")!)!.cgImage!
    `);
  swift = replaceRegion(swift, 'let unit = (0.075', '/// Rotation by', `
        let distance = 26.0 * position
        return CGPoint(x: (distance - box.minX) / box.width, y: (distance - box.minY) / box.height)
    }
    `);
  swift = replaceRegion(swift, 'let mask = CAShapeLayer()', 'glow.mask = mask', `let mask = CALayer()
        mask.frame = Self.box
        mask.contents = Self.whale
        glyph.contents = Self.whale
        `);
  swift = replaceRegion(swift, 'if Self.images[scale]', '/// Show or hide the pointer', `glyph.contentsScale = scale
    }

    `);
  swift = swift.replace(/ +glyph\.contents = Self\.images\[lastScale\].*\r?\n/g, '');
  writeFileSync(mac, swift);

  // A packaged helper lives beside the app executable, while non-code
  // resources must be signed under Contents/Resources. Keep bare dev support.
  const lighting = file('macos/BorderLighting.swift');
  const metal = readFileSync(lighting, 'utf8');
  writeFileSync(lighting, replaceRegion(metal, 'resource: Bundle.main.executableURL?', '.deletingLastPathComponent().appendingPathComponent("WindowBorder.metal")',
    'resource: Bundle.main.url(forResource: "WindowBorder", withExtension: "metal") ?? Bundle.main.executableURL?'));

  const shader = file('window-border/BorderColor.h');
  const accent = [...Buffer.from(glow.color.slice(1), 'hex')];
  const color = weight => accent.map(channel => Math.round(channel * weight)).join(', ');
  const text = readFileSync(shader, 'utf8');
  writeFileSync(shader, replaceRegion(text, 'float4 base = float4(', 'float4 accent = float4(', `float4 base = float4(${color(0.72)}, 255) / 255.f;
  float4 mid = float4(${color(1)}, 255) / 255.f;
  `));
}
