package gpu

import (
	"fmt"
	"regexp"
	"strings"
)

// SanitizeGLSL normalizes OpenGL ES 2.0 / 3.0 / 3.1 / 3.2 shaders for strict WebGL2 compilation.
// - Normalizes `#version 310 es` / `320 es` -> `#version 300 es`
// - Strips unsupported `#extension GL_OES_*` / `GL_EXT_*` directives that are built-in in WebGL2
// - Rewrites `samplerExternalOES` -> `sampler2D`
// - Injects `precision highp float; precision highp int;` into fragment shaders when absent
func SanitizeGLSL(src string, shaderType uint32) string {
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.TrimLeft(src, "\xef\xbb\xbf \t\n")

	lines := strings.Split(src, "\n")
	versionLine := ""
	isES3 := false
	hasFloatPrecision := false
	hasIntPrecision := false
	outLines := make([]string, 0, len(lines)+4)

	for _, raw := range lines {
		trim := strings.TrimSpace(raw)
		if strings.HasPrefix(trim, "#version") {
			if strings.Contains(trim, "300") || strings.Contains(trim, "310") || strings.Contains(trim, "320") {
				versionLine = "#version 300 es"
				isES3 = true
			} else if strings.Contains(trim, "100") {
				versionLine = "#version 100"
			} else if strings.Contains(trim, "330") || strings.Contains(trim, "4") {
				versionLine = "#version 300 es"
				isES3 = true
			} else {
				versionLine = "#version 100"
			}
			continue
		}
		if strings.HasPrefix(trim, "#extension") {
			// WebGL2 natively supports derivatives, textureLod, fragDepth, etc., and rejects GL_OES_EGL_image_external
			low := strings.ToLower(trim)
			if strings.Contains(low, "gl_oes_egl_image_external") ||
				strings.Contains(low, "gl_oes_standard_derivatives") ||
				strings.Contains(low, "gl_ext_shader_texture_lod") ||
				strings.Contains(low, "gl_ext_frag_depth") ||
				strings.Contains(low, "gl_ext_draw_buffers") ||
				strings.Contains(low, "gl_oes_texture_float") ||
				strings.Contains(low, "gl_oes_texture_half_float") ||
				strings.Contains(low, "gl_ext_gpu_shader5") ||
				strings.Contains(low, "gl_oes_sample_variables") {
				continue
			}
		}
		if strings.HasPrefix(trim, "precision ") {
			if strings.Contains(trim, "float") {
				hasFloatPrecision = true
			}
			if strings.Contains(trim, "int") {
				hasIntPrecision = true
			}
		}
		if strings.Contains(raw, "samplerExternalOES") {
			raw = strings.ReplaceAll(raw, "samplerExternalOES", "sampler2D")
		}
		outLines = append(outLines, raw)
	}

	var b strings.Builder
	if versionLine != "" {
		b.WriteString(versionLine)
		b.WriteByte('\n')
	}
	if shaderType == GL_FRAGMENT_SHADER {
		if !hasFloatPrecision {
			b.WriteString("precision highp float;\n")
		}
		if isES3 && !hasIntPrecision {
			b.WriteString("precision highp int;\n")
		}
	} else if isES3 && !hasFloatPrecision {
		b.WriteString("precision highp float;\n")
	}
	b.WriteString(strings.Join(outLines, "\n"))
	return b.String()
}

// MSLTranspileResult contains the generated GLSL ES 3.00 source and binding metadata
// so the Metal bridge can map `setVertexBuffer:atIndex:` / `setFragmentTexture:atIndex:`
// onto WebGL2 attributes, uniforms, and texture units.
type MSLTranspileResult struct {
	GLSL             string
	Stage            uint32 // GL_VERTEX_SHADER or GL_FRAGMENT_SHADER
	FuncName         string
	UniformBuffers   []MSLBufferBinding // buffer(N) uniform structs
	UniformFields    []MSLUniformField  // flattened scalar/vec/mat uniforms for direct upload
	TextureBindings  []MSLTextureBinding
	VertexAttributes []MSLVertexAttr
}

type MSLBufferBinding struct {
	Index    int
	TypeName string
	VarName  string
}

type MSLUniformField struct {
	BufferIndex int
	FieldName   string
	GLSLName    string
	GLSLType    string
	ByteOffset  int
	ByteSize    int
}

type MSLTextureBinding struct {
	Index   int
	VarName string
}

type MSLVertexAttr struct {
	Location int
	Name     string
	GLSLType string
	Offset   int
}

type mslStructDef struct {
	Name   string
	Fields []mslStructField
}

type mslStructField struct {
	Type     string
	Name     string
	Attr     string // e.g. "position", "attribute(0)", "color(0)", "stage_in"
	AttrIdx  int
	HasIndex bool
}

var (
	reMSLStruct  = regexp.MustCompile(`(?s)\bstruct\s+([A-Za-z_]\w*)\s*\{([^}]*)\}\s*;`)
	reMSLField   = regexp.MustCompile(`^\s*([A-Za-z_]\w*)\s+([A-Za-z_]\w*)(?:\s*\[\[\s*([A-Za-z_]\w*(?:\s*\(\s*\d+\s*\))?)\s*\]\])?\s*;`)
	reMSLFuncHdr = regexp.MustCompile(`\b(vertex|fragment)\s+([A-Za-z_]\w*)\s+([A-Za-z_]\w*)\s*\(`)
	reMSLAttrIdx = regexp.MustCompile(`([A-Za-z_]\w*)\s*(?:\(\s*(\d+)\s*\))?`)
	reMSLSample  = regexp.MustCompile(`\b([A-Za-z_]\w*)\s*\.\s*sample\s*\(\s*[A-Za-z_]\w*\s*,\s*([^)]+)\)`)
)

func mslTypeToGLSL(t string) string {
	switch strings.TrimSpace(t) {
	case "float", "half":
		return "float"
	case "float2", "half2", "packed_float2":
		return "vec2"
	case "float3", "half3", "packed_float3":
		return "vec3"
	case "float4", "half4", "packed_float4":
		return "vec4"
	case "float2x2", "half2x2":
		return "mat2"
	case "float3x3", "half3x3":
		return "mat3"
	case "float4x4", "half4x4":
		return "mat4"
	case "int", "short":
		return "int"
	case "int2":
		return "ivec2"
	case "int3":
		return "ivec3"
	case "int4":
		return "ivec4"
	case "uint", "ushort":
		return "uint"
	case "uint2":
		return "uvec2"
	case "uint3":
		return "uvec3"
	case "uint4":
		return "uvec4"
	case "bool":
		return "bool"
	default:
		return t
	}
}

func glslTypeSizeAndAlign(gt string) (size, align int) {
	switch gt {
	case "float", "int", "uint", "bool":
		return 4, 4
	case "vec2", "ivec2", "uvec2":
		return 8, 8
	case "vec3", "ivec3", "uvec3":
		return 16, 16 // Metal SIMD float3 is 16-byte aligned!
	case "vec4", "ivec4", "uvec4":
		return 16, 16
	case "mat2":
		return 16, 8
	case "mat3":
		return 48, 16
	case "mat4":
		return 64, 16
	default:
		return 16, 16
	}
}

func parseMSLStructs(src string) map[string]mslStructDef {
	out := make(map[string]mslStructDef)
	for _, m := range reMSLStruct.FindAllStringSubmatch(src, -1) {
		sd := mslStructDef{Name: m[1]}
		for _, line := range strings.Split(m[2], "\n") {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "//") {
				continue
			}
			fm := reMSLField.FindStringSubmatch(line)
			if fm == nil {
				continue
			}
			f := mslStructField{Type: fm[1], Name: fm[2]}
			if fm[3] != "" {
				am := reMSLAttrIdx.FindStringSubmatch(fm[3])
				if am != nil {
					f.Attr = am[1]
					if am[2] != "" {
						fmt.Sscanf(am[2], "%d", &f.AttrIdx)
						f.HasIndex = true
					}
				}
			}
			sd.Fields = append(sd.Fields, f)
		}
		out[sd.Name] = sd
	}
	return out
}

func extractBalanced(src string, openIdx int, openCh, closeCh byte) (string, int) {
	depth := 0
	for i := openIdx; i < len(src); i++ {
		if src[i] == openCh {
			depth++
		} else if src[i] == closeCh {
			depth--
			if depth == 0 {
				return src[openIdx+1 : i], i
			}
		}
	}
	return "", -1
}

// TranspileMSLToGLSL translates a named `vertex` or `fragment` entry point from Metal Shading Language
// into a WebGL2 `#version 300 es` shader along with uniform/attribute/texture binding metadata.
func TranspileMSLToGLSL(mslSrc, funcName string) (*MSLTranspileResult, error) {
	structs := parseMSLStructs(mslSrc)
	matches := reMSLFuncHdr.FindAllStringSubmatchIndex(mslSrc, -1)
	for _, idx := range matches {
		stageStr := mslSrc[idx[2]:idx[3]]
		retType := mslSrc[idx[4]:idx[5]]
		name := mslSrc[idx[6]:idx[7]]
		if name != funcName {
			continue
		}
		paramsStr, closeParen := extractBalanced(mslSrc, idx[1]-1, '(', ')')
		if closeParen < 0 {
			continue
		}
		braceRel := strings.IndexByte(mslSrc[closeParen+1:], '{')
		if braceRel < 0 {
			continue
		}
		body, _ := extractBalanced(mslSrc, closeParen+1+braceRel, '{', '}')
		res := &MSLTranspileResult{
			FuncName: funcName,
		}
		if stageStr == "vertex" {
			res.Stage = GL_VERTEX_SHADER
		} else {
			res.Stage = GL_FRAGMENT_SHADER
		}

		var glsl strings.Builder
		glsl.WriteString("#version 300 es\n")
		glsl.WriteString("precision highp float;\nprecision highp int;\n")

		// Rewrite common MSL math helpers and types inside body
		body = rewriteMSLBodyExprs(body)

		// Parse parameters
		var stageInVar, stageInType string
		var vertexIDVar string
		var instanceIDVar string
		var uniformVarPrefixes []struct {
			varName string
			bufIdx  int
			isPtr   bool
		}

		for _, rawParam := range strings.Split(paramsStr, ",") {
			p := strings.TrimSpace(rawParam)
			if p == "" {
				continue
			}
			// Extract [[...]]
			attrName := ""
			attrIdx := 0
			if lb := strings.Index(p, "[["); lb >= 0 {
				if rb := strings.Index(p[lb:], "]]"); rb >= 0 {
					attrRaw := strings.TrimSpace(p[lb+2 : lb+rb])
					am := reMSLAttrIdx.FindStringSubmatch(attrRaw)
					if am != nil {
						attrName = am[1]
						if am[2] != "" {
							fmt.Sscanf(am[2], "%d", &attrIdx)
						}
					}
					p = strings.TrimSpace(p[:lb] + " " + p[lb+rb+2:])
				}
			}

			// Strip Metal qualifiers
			isPtr := strings.Contains(p, "*") || strings.Contains(p, "&")
			pClean := strings.NewReplacer("constant ", "", "device ", "", "thread ", "", "const ", "", "*", " ", "&", " ").Replace(p)
			tokens := strings.Fields(pClean)
			if len(tokens) < 2 {
				continue
			}
			pType := tokens[len(tokens)-2]
			pVar := tokens[len(tokens)-1]

			switch attrName {
			case "stage_in":
				stageInVar = pVar
				stageInType = pType
			case "vertex_id":
				vertexIDVar = pVar
			case "instance_id":
				instanceIDVar = pVar
			case "texture":
				res.TextureBindings = append(res.TextureBindings, MSLTextureBinding{Index: attrIdx, VarName: pVar})
				fmt.Fprintf(&glsl, "uniform sampler2D %s;\n", pVar)
			case "sampler":
				// Handled inline via tex.sample(smp, uv) -> texture(tex, uv)
			case "buffer":
				res.UniformBuffers = append(res.UniformBuffers, MSLBufferBinding{Index: attrIdx, TypeName: pType, VarName: pVar})
				if sd, ok := structs[pType]; ok {
					// Check if this is a vertex array buffer (device Vertex *verts [[buffer(0)]]) in a vertex shader
					// vs a uniform struct (constant Uniforms &u [[buffer(1)]]).
					isVertexStruct := res.Stage == GL_VERTEX_SHADER && strings.Contains(rawParam, "device ") && strings.Contains(rawParam, "*")
					if isVertexStruct {
						// Emit vertex attributes for each struct field and bind `pVar` via attribute locals
						off := 0
						for fi, f := range sd.Fields {
							gt := mslTypeToGLSL(f.Type)
							sz, al := glslTypeSizeAndAlign(gt)
							if strings.HasPrefix(strings.TrimSpace(f.Type), "packed_") {
								al = 4
							}
							if off%al != 0 {
								off += al - (off % al)
							}
							loc := fi
							if f.HasIndex {
								loc = f.AttrIdx
							}
							res.VertexAttributes = append(res.VertexAttributes, MSLVertexAttr{
								Location: loc, Name: f.Name, GLSLType: gt, Offset: off,
							})
							fmt.Fprintf(&glsl, "layout(location=%d) in %s _va_%s;\n", loc, gt, f.Name)
							off += sz
						}
						// Rewrite `verts[vid].field` -> `_va_field`
						reArr := regexp.MustCompile(`\b` + regexp.QuoteMeta(pVar) + `\s*\[\s*[^\]]+\s*\]\s*\.\s*([A-Za-z_]\w*)`)
						body = reArr.ReplaceAllString(body, `_va_$1`)
					} else {
						// Uniform struct: flatten fields into uniforms `u_b<N>_<field>` with exact Metal layout offsets!
						off := 0
						for _, f := range sd.Fields {
							gt := mslTypeToGLSL(f.Type)
							sz, al := glslTypeSizeAndAlign(gt)
							if off%al != 0 {
								off += al - (off % al)
							}
							gName := fmt.Sprintf("_ub%d_%s", attrIdx, f.Name)
							res.UniformFields = append(res.UniformFields, MSLUniformField{
								BufferIndex: attrIdx,
								FieldName:   f.Name,
								GLSLName:    gName,
								GLSLType:    gt,
								ByteOffset:  off,
								ByteSize:    sz,
							})
							fmt.Fprintf(&glsl, "uniform %s %s;\n", gt, gName)
							off += sz
						}
						uniformVarPrefixes = append(uniformVarPrefixes, struct {
							varName string
							bufIdx  int
							isPtr   bool
						}{pVar, attrIdx, isPtr})
					}
				} else {
					gt := mslTypeToGLSL(pType)
					sz, _ := glslTypeSizeAndAlign(gt)
					gName := fmt.Sprintf("_ub%d_val", attrIdx)
					res.UniformFields = append(res.UniformFields, MSLUniformField{
						BufferIndex: attrIdx, FieldName: pVar, GLSLName: gName, GLSLType: gt, ByteOffset: 0, ByteSize: sz,
					})
					fmt.Fprintf(&glsl, "uniform %s %s;\n", gt, gName)
					reDirect := regexp.MustCompile(`\b` + regexp.QuoteMeta(pVar) + `\b`)
					body = reDirect.ReplaceAllString(body, gName)
				}
			}
		}

		// Handle stage_in struct
		if stageInVar != "" {
			if sd, ok := structs[stageInType]; ok {
				if res.Stage == GL_VERTEX_SHADER {
					off := 0
					for fi, f := range sd.Fields {
						gt := mslTypeToGLSL(f.Type)
						sz, al := glslTypeSizeAndAlign(gt)
						if strings.HasPrefix(strings.TrimSpace(f.Type), "packed_") {
							al = 4
						}
						if off%al != 0 {
							off += al - (off % al)
						}
						loc := fi
						if f.Attr == "attribute" && f.HasIndex {
							loc = f.AttrIdx
						}
						res.VertexAttributes = append(res.VertexAttributes, MSLVertexAttr{
							Location: loc, Name: f.Name, GLSLType: gt, Offset: off,
						})
						fmt.Fprintf(&glsl, "layout(location=%d) in %s _in_%s;\n", loc, gt, f.Name)
						off += sz
					}
					reIn := regexp.MustCompile(`\b` + regexp.QuoteMeta(stageInVar) + `\s*\.\s*([A-Za-z_]\w*)`)
					body = reIn.ReplaceAllString(body, `_in_$1`)
				} else {
					// Fragment stage_in: varyings coming from vertex shader!
					for _, f := range sd.Fields {
						if f.Attr == "position" {
							continue
						}
						gt := mslTypeToGLSL(f.Type)
						fmt.Fprintf(&glsl, "in %s _v_%s;\n", gt, f.Name)
					}
					reInPos := regexp.MustCompile(`\b` + regexp.QuoteMeta(stageInVar) + `\s*\.\s*position\b`)
					body = reInPos.ReplaceAllString(body, `gl_FragCoord`)
					reIn := regexp.MustCompile(`\b` + regexp.QuoteMeta(stageInVar) + `\s*\.\s*([A-Za-z_]\w*)`)
					body = reIn.ReplaceAllString(body, `_v_$1`)
				}
			}
		}

		// Handle struct outputs (vertex -> varyings + gl_Position; fragment -> fragColor)
		retStruct, isRetStruct := structs[retType]
		if res.Stage == GL_VERTEX_SHADER && isRetStruct {
			fmt.Fprintf(&glsl, "struct %s {\n", retStruct.Name)
			for _, f := range retStruct.Fields {
				fmt.Fprintf(&glsl, "  %s %s;\n", mslTypeToGLSL(f.Type), f.Name)
			}
			glsl.WriteString("};\n")
			for _, f := range retStruct.Fields {
				if f.Attr == "position" {
					continue
				}
				fmt.Fprintf(&glsl, "out %s _v_%s;\n", mslTypeToGLSL(f.Type), f.Name)
			}
		} else if res.Stage == GL_FRAGMENT_SHADER {
			glsl.WriteString("out vec4 _fragColor;\n")
		}

		// Rewrite uniform struct member accesses (`u.mvp` or `u->mvp` -> `_ub1_mvp`)
		for _, uv := range uniformVarPrefixes {
			reMem := regexp.MustCompile(`\b` + regexp.QuoteMeta(uv.varName) + `\s*(?:\.|->)\s*([A-Za-z_]\w*)`)
			body = reMem.ReplaceAllString(body, fmt.Sprintf("_ub%d_$1", uv.bufIdx))
		}

		// Rewrite vertex_id / instance_id
		if vertexIDVar != "" {
			reVid := regexp.MustCompile(`\b` + regexp.QuoteMeta(vertexIDVar) + `\b`)
			body = reVid.ReplaceAllString(body, "uint(gl_VertexID)")
		}
		if instanceIDVar != "" {
			reIid := regexp.MustCompile(`\b` + regexp.QuoteMeta(instanceIDVar) + `\b`)
			body = reIid.ReplaceAllString(body, "uint(gl_InstanceID)")
		}

		// Rewrite `return <expr>;`
		reRet := regexp.MustCompile(`\breturn\s+([^;]+);`)
		if res.Stage == GL_VERTEX_SHADER && isRetStruct {
			var retExpand strings.Builder
			retExpand.WriteString("{ " + retStruct.Name + " _ret = $1;\n")
			for _, f := range retStruct.Fields {
				if f.Attr == "position" {
					retExpand.WriteString("  gl_Position = _ret." + f.Name + ";\n")
				} else {
					retExpand.WriteString("  _v_" + f.Name + " = _ret." + f.Name + ";\n")
				}
			}
			retExpand.WriteString("  return; }")
			body = reRet.ReplaceAllString(body, retExpand.String())
		} else if res.Stage == GL_VERTEX_SHADER {
			body = reRet.ReplaceAllString(body, "{ gl_Position = $1; return; }")
		} else {
			body = reRet.ReplaceAllString(body, "{ _fragColor = $1; return; }")
		}

		// Escape GLSL ES 3.00 reserved keywords commonly used as MSL local variable names (e.g. `VertexOut out;`)
		body = regexp.MustCompile(`\bout\b`).ReplaceAllString(body, "_msl_out")
		body = regexp.MustCompile(`\bin\b`).ReplaceAllString(body, "_msl_in")
		body = regexp.MustCompile(`\binput\b`).ReplaceAllString(body, "_msl_input")
		body = regexp.MustCompile(`\boutput\b`).ReplaceAllString(body, "_msl_output")

		glsl.WriteString("void main() {\n")
		glsl.WriteString(body)
		glsl.WriteString("\n}\n")

		res.GLSL = glsl.String()
		return res, nil
	}
	return nil, fmt.Errorf("MSL function %q not found", funcName)
}

func rewriteMSLBodyExprs(body string) string {
	// tex.sample(smp, uv) -> texture(tex, uv)
	body = reMSLSample.ReplaceAllString(body, "texture($1, $2)")
	// saturate(x) -> clamp(x, 0.0, 1.0)
	reSat := regexp.MustCompile(`\bsaturate\s*\(([^)]+)\)`)
	body = reSat.ReplaceAllString(body, "clamp($1, 0.0, 1.0)")
	// Replace MSL vector/matrix/scalar type names as constructors & declarations
	replacements := [][2]string{
		{`\bfloat4x4\b`, "mat4"},
		{`\bfloat3x3\b`, "mat3"},
		{`\bfloat2x2\b`, "mat2"},
		{`\bhalf4x4\b`, "mat4"},
		{`\bhalf3x3\b`, "mat3"},
		{`\bfloat4\b`, "vec4"},
		{`\bfloat3\b`, "vec3"},
		{`\bfloat2\b`, "vec2"},
		{`\bhalf4\b`, "vec4"},
		{`\bhalf3\b`, "vec3"},
		{`\bhalf2\b`, "vec2"},
		{`\bhalf\b`, "float"},
		{`\bint4\b`, "ivec4"},
		{`\bint3\b`, "ivec3"},
		{`\bint2\b`, "ivec2"},
		{`\buint4\b`, "uvec4"},
		{`\buint3\b`, "uvec3"},
		{`\buint2\b`, "uvec2"},
	}
	for _, r := range replacements {
		body = regexp.MustCompile(r[0]).ReplaceAllString(body, r[1])
	}
	// Strip float literal suffixes (1.0f / 0.5h -> 1.0 / 0.5)
	body = regexp.MustCompile(`(\d+\.\d*|\.\d+)[fFhH]\b`).ReplaceAllString(body, "$1")
	return body
}
