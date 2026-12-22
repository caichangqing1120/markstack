package themepack

import (
	"strings"
)

// Variant defines the paired whole-workbench and editorial document palette for either Light or Dark mode.
type Variant struct {
	Paper        uint32
	Sidebar      uint32
	Bar          uint32
	Elevated     uint32
	Well         uint32
	Ink          uint32
	InkSecondary uint32
	Muted        uint32
	Accent       uint32
	AccentFill   uint32
	QuoteFill    uint32
	QuoteBar     uint32
	TableHeader  uint32
	TableStripe  uint32
	DocBorder    uint32
	CodeFill     uint32
}

// Family defines one of MarkStack's 8 built-in paired whole-workbench theme families.
type Family struct {
	Key          string
	Zh, En       string
	SubZh, SubEn string
	Light        Variant
	Dark         Variant
}

// Variant returns the Light or Dark variant specification for this theme family.
func (spec Family) Variant(dark bool) Variant {
	if dark {
		return spec.Dark
	}
	return spec.Light
}

var builtin = [8]Family{
	{
		Key: "paper", Zh: "素纸", En: "Paper", SubZh: "素纸墨色 · 安静写作", SubEn: "Quiet paper & ink",
		Light: Variant{
			Paper: 0xfdfcf9, Sidebar: 0xf0efeb, Bar: 0xf6f5f1, Elevated: 0xffffff, Well: 0xe7e5de,
			Ink: 0x262521, InkSecondary: 0x53514b, Muted: 0x69665e, Accent: 0x99472e, AccentFill: 0xa84e32,
			QuoteFill: 0xf3f1eb, QuoteBar: 0x8b8171, TableHeader: 0xeeece5, TableStripe: 0xf7f5f0, DocBorder: 0x817b6e, CodeFill: 0xf3f1eb,
		},
		Dark: Variant{
			Paper: 0x22221f, Sidebar: 0x1b1b18, Bar: 0x1e1e1b, Elevated: 0x2c2c27, Well: 0x161613,
			Ink: 0xeeeae1, InkSecondary: 0xc2bdb2, Muted: 0xa09b90, Accent: 0xedab8c, AccentFill: 0xa84e32,
			QuoteFill: 0x2a2924, QuoteBar: 0x9a9081, TableHeader: 0x2c2b25, TableStripe: 0x26251f, DocBorder: 0x969080, CodeFill: 0x1c1c18,
		},
	},
	{
		Key: "warm", Zh: "宣暖", En: "Warm", SubZh: "温润宣纸 · 久读不倦", SubEn: "Warm rice paper & cinnabar",
		Light: Variant{
			Paper: 0xfaf6ee, Sidebar: 0xf0eadf, Bar: 0xf5f0e6, Elevated: 0xfdfbf6, Well: 0xe6dfd1,
			Ink: 0x231f1b, InkSecondary: 0x524940, Muted: 0x695e53, Accent: 0xa63c24, AccentFill: 0xb54228,
			QuoteFill: 0xf2ece1, QuoteBar: 0x7d6f60, TableHeader: 0xefe8dc, TableStripe: 0xf5efe5, DocBorder: 0x7c6e5f, CodeFill: 0xf3ede3,
		},
		Dark: Variant{
			Paper: 0x221f1c, Sidebar: 0x1a1715, Bar: 0x1d1b18, Elevated: 0x2b2723, Well: 0x151311,
			Ink: 0xf0eae1, InkSecondary: 0xc4baac, Muted: 0xa69b8c, Accent: 0xf49d84, AccentFill: 0xb8432a,
			QuoteFill: 0x2b2723, QuoteBar: 0x998c7c, TableHeader: 0x2c2824, TableStripe: 0x26231f, DocBorder: 0x968979, CodeFill: 0x1a1815,
		},
	},
	{
		Key: "mist", Zh: "云雾", En: "Mist", SubZh: "清冽晨雾 · 技术文档", SubEn: "Cool glacier slate & blue",
		Light: Variant{
			Paper: 0xf8fafd, Sidebar: 0xedf1f7, Bar: 0xf2f6fa, Elevated: 0xffffff, Well: 0xe1e7f0,
			Ink: 0x18202b, InkSecondary: 0x414f61, Muted: 0x576578, Accent: 0x0753ad, AccentFill: 0x0958b8,
			QuoteFill: 0xeff4fa, QuoteBar: 0x67778b, TableHeader: 0xebf0f7, TableStripe: 0xf3f6fb, DocBorder: 0x6e7e92, CodeFill: 0xeff3f8,
		},
		Dark: Variant{
			Paper: 0x11161f, Sidebar: 0x0c1017, Bar: 0x0e131b, Elevated: 0x18202c, Well: 0x090d13,
			Ink: 0xe6edf5, InkSecondary: 0xb0bccd, Muted: 0x92a1b5, Accent: 0x79b8ff, AccentFill: 0x1f6feb,
			QuoteFill: 0x18202d, QuoteBar: 0x8294ac, TableHeader: 0x1a2331, TableStripe: 0x151c27, DocBorder: 0x7e90a8, CodeFill: 0x151c26,
		},
	},
	{
		Key: "pine", Zh: "松烟", En: "Pine", SubZh: "青瓷松墨 · 沉静专注", SubEn: "Celadon paper & pine ink",
		Light: Variant{
			Paper: 0xf2f7f4, Sidebar: 0xe6efe9, Bar: 0xecf3ee, Elevated: 0xf9fcfa, Well: 0xdae6de,
			Ink: 0x19251f, InkSecondary: 0x3b4e44, Muted: 0x50665a, Accent: 0x185e46, AccentFill: 0x1b684e,
			QuoteFill: 0xe7f0ea, QuoteBar: 0x627a6d, TableHeader: 0xe4ede7, TableStripe: 0xecf4ef, DocBorder: 0x677f72, CodeFill: 0xeaf2ed,
		},
		Dark: Variant{
			Paper: 0x17201c, Sidebar: 0x111815, Bar: 0x141c18, Elevated: 0x1f2b26, Well: 0x0e1411,
			Ink: 0xe6f0eb, InkSecondary: 0xb2c4ba, Muted: 0x93a89c, Accent: 0x7ad6b6, AccentFill: 0x1d7557,
			QuoteFill: 0x1e2a25, QuoteBar: 0x839c8e, TableHeader: 0x202d27, TableStripe: 0x1b2520, DocBorder: 0x829a8c, CodeFill: 0x131a17,
		},
	},
	{
		Key: "graphite", Zh: "石墨", En: "Graphite", SubZh: "极简银灰 · 纯粹克制", SubEn: "Monochrome architectural stone",
		Light: Variant{
			Paper: 0xf4f4f6, Sidebar: 0xe8e8ec, Bar: 0xeeeeef, Elevated: 0xfafafc, Well: 0xdddddf,
			Ink: 0x18181b, InkSecondary: 0x45454e, Muted: 0x5c5c68, Accent: 0x37438a, AccentFill: 0x3d4b99,
			QuoteFill: 0xeaeaee, QuoteBar: 0x6e6e7c, TableHeader: 0xe7e7ec, TableStripe: 0xefeff3, DocBorder: 0x70707e, CodeFill: 0xededf0,
		},
		Dark: Variant{
			Paper: 0x151518, Sidebar: 0x0f0f12, Bar: 0x121215, Elevated: 0x1e1e23, Well: 0x0c0c0e,
			Ink: 0xebebf0, InkSecondary: 0xb7b7c2, Muted: 0x9898a6, Accent: 0xa6b5ff, AccentFill: 0x4f46e5,
			QuoteFill: 0x1d1d22, QuoteBar: 0x878796, TableHeader: 0x1f1f25, TableStripe: 0x19191e, DocBorder: 0x858594, CodeFill: 0x111114,
		},
	},
	{
		Key: "sakura", Zh: "樱染", En: "Sakura", SubZh: "薄樱和纸 · 柔和雅致", SubEn: "Soft blossom washi & plum",
		Light: Variant{
			Paper: 0xfcf6f8, Sidebar: 0xf3e9ed, Bar: 0xf8eff2, Elevated: 0xfffdfd, Well: 0xe9dce1,
			Ink: 0x261a1f, InkSecondary: 0x57424b, Muted: 0x6e5560, Accent: 0x9c2b54, AccentFill: 0xad315e,
			QuoteFill: 0xf4eaee, QuoteBar: 0x826873, TableHeader: 0xf1e6eb, TableStripe: 0xf7eef2, DocBorder: 0x806772, CodeFill: 0xf5ecef,
		},
		Dark: Variant{
			Paper: 0x21191d, Sidebar: 0x191216, Bar: 0x1d1519, Elevated: 0x2a2025, Well: 0x140f12,
			Ink: 0xf3e9ed, InkSecondary: 0xc8b5bd, Muted: 0xaa949e, Accent: 0xf89cc1, AccentFill: 0xb83566,
			QuoteFill: 0x2a2025, QuoteBar: 0x9b838e, TableHeader: 0x2c2227, TableStripe: 0x251c21, DocBorder: 0x99818c, CodeFill: 0x191316,
		},
	},
	{
		Key: "amber", Zh: "琥珀", En: "Amber", SubZh: "古籍羊皮 · 书斋暖光", SubEn: "Classic vellum & burnt sienna",
		Light: Variant{
			Paper: 0xf8f0df, Sidebar: 0xeee3cc, Bar: 0xf3e9d5, Elevated: 0xfcf7ec, Well: 0xe4d6ba,
			Ink: 0x2a1e13, InkSecondary: 0x564230, Muted: 0x6b533e, Accent: 0x8c3c12, AccentFill: 0x9e4516,
			QuoteFill: 0xefe4ce, QuoteBar: 0x82684c, TableHeader: 0xede1c9, TableStripe: 0xf3ead7, DocBorder: 0x80674c, CodeFill: 0xf2e8d4,
		},
		Dark: Variant{
			Paper: 0x241d16, Sidebar: 0x1b1510, Bar: 0x1f1913, Elevated: 0x2e251d, Well: 0x16110d,
			Ink: 0xf4e8d5, InkSecondary: 0xcab8a0, Muted: 0xac987e, Accent: 0xf8bc7c, AccentFill: 0xb45309,
			QuoteFill: 0x2d241c, QuoteBar: 0x9e886d, TableHeader: 0x30261e, TableStripe: 0x282019, DocBorder: 0x9c866b, CodeFill: 0x1c1611,
		},
	},
	{
		Key: "nord", Zh: "北境", En: "Nord", SubZh: "极地冰川 · 冷静平衡", SubEn: "Arctic frost & polar night",
		Light: Variant{
			Paper: 0xeceff4, Sidebar: 0xe1e6ef, Bar: 0xe6ebf3, Elevated: 0xf5f7fb, Well: 0xd5dde9,
			Ink: 0x222731, InkSecondary: 0x3f4859, Muted: 0x515c70, Accent: 0x1f4d70, AccentFill: 0x265b82,
			QuoteFill: 0xe2e8f0, QuoteBar: 0x627188, TableHeader: 0xdfe5ee, TableStripe: 0xe7ecf3, DocBorder: 0x66758c, CodeFill: 0xe5eaf2,
		},
		Dark: Variant{
			Paper: 0x282e39, Sidebar: 0x20252e, Bar: 0x232933, Elevated: 0x323947, Well: 0x1b1f27,
			Ink: 0xeceff4, InkSecondary: 0xc3ccd9, Muted: 0xa2afc2, Accent: 0x8fd4e4, AccentFill: 0x2b6cb0,
			QuoteFill: 0x313846, QuoteBar: 0x94a3b8, TableHeader: 0x343c4b, TableStripe: 0x2d3440, DocBorder: 0x95a4ba, CodeFill: 0x212630,
		},
	},
}

// CanonicalKey maps empty or legacy theme names onto the 8 built-in theme family keys,
// preserving custom:<slug> keys unchanged.
func CanonicalKey(key string) string {
	switch strings.TrimSpace(key) {
	case "", "standard", "paper":
		return "paper"
	case "soft", "warm":
		return "warm"
	case "github", "mist":
		return "mist"
	case "parchment", "academic", "amber":
		return "amber"
	case "pine", "graphite", "sakura", "nord":
		return strings.TrimSpace(key)
	default:
		if strings.HasPrefix(key, "custom:") {
			return key
		}
		return "paper"
	}
}

func LookupFamily(key string) (Family, bool) {
	canonical := CanonicalKey(key)
	for _, spec := range builtin {
		if spec.Key == canonical {
			return spec, true
		}
	}
	return builtin[0], false
}

// BuiltinFamilies returns a copy in the order used by the settings and palette.
func BuiltinFamilies() [8]Family { return builtin }
