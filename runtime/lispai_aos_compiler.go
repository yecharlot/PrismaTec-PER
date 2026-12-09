package per

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// CompileLISPAIAOS compiles the original AlsetOS LISPAI-AOS S-expression
// surface into a validated PER manifest. It is a pure compiler: it performs no
// file, network, UI, deployment, or entity mutation operations.
func CompileLISPAIAOS(source string, rootCID RootCID) (AOSManifest, error) {
	if strings.TrimSpace(string(rootCID)) == "" {
		return AOSManifest{}, fmt.Errorf("%w: AOS RootCID is required", ErrInvalidConfig)
	}
	wrapped := "(begin\n" + source + "\n)"
	form, err := ParseLispValue(wrapped, DefaultLispParseOptions())
	if err != nil {
		return AOSManifest{}, fmt.Errorf("per: parse LISPAI-AOS: %w", err)
	}
	forms, ok := form.(LispList)
	if !ok {
		return AOSManifest{}, fmt.Errorf("%w: AOS source must contain top-level forms", ErrInvalidConfig)
	}
	top := forms.Elements()
	if len(top) == 0 || symbolName(top[0]) != "begin" {
		return AOSManifest{}, fmt.Errorf("%w: invalid AOS source wrapper", ErrInvalidConfig)
	}
	manifest := AOSManifest{
		SchemaVersion: AOSManifestSchemaVersion,
		RootCID: rootCID,
		Platform: "AlsetOS",
		Version: "1.0.0",
		Source: "lispai-aos",
		Surfaces: make(map[string]AOSUINode),
		Meta: make(map[string]string),
	}
	flowSeen := false
	for _, raw := range top[1:] {
		form, ok := raw.(LispList)
		if !ok {
			return AOSManifest{}, fmt.Errorf("%w: AOS top-level declaration must be a list", ErrInvalidConfig)
		}
		parts := form.Elements()
		if len(parts) == 0 {
			return AOSManifest{}, fmt.Errorf("%w: empty AOS top-level declaration", ErrInvalidConfig)
		}
		switch symbolName(parts[0]) {
		case "flow":
			if flowSeen {
				return AOSManifest{}, fmt.Errorf("%w: duplicate AOS flow declaration", ErrInvalidConfig)
			}
			flowSeen = true
			if err := compileAOSFlow(&manifest, parts); err != nil {
				return AOSManifest{}, err
			}
		case "orge":
			organism, surface, err := compileAOSOrganism(parts)
			if err != nil {
				return AOSManifest{}, err
			}
			manifest.Organisms = append(manifest.Organisms, organism)
			if surface != nil {
				manifest.Surfaces[organism.OID] = *surface
				if manifest.SurfaceOID == "" {
					manifest.SurfaceOID = organism.OID
				}
			}
		default:
			return AOSManifest{}, fmt.Errorf("%w: unknown AOS top-level form %q", ErrInvalidConfig, symbolName(parts[0]))
		}
	}
	if !flowSeen || manifest.Name == "" {
		return AOSManifest{}, fmt.Errorf("%w: LISPAI-AOS requires one (flow name ...)", ErrInvalidConfig)
	}
	if manifest.Name == "" || len(manifest.Organisms) == 0 {
		return AOSManifest{}, fmt.Errorf("%w: flow requires at least one orge", ErrInvalidConfig)
	}
	if manifest.SurfaceOID != "" {
		manifest.Meta["surface"] = manifest.SurfaceOID
	}
	if len(manifest.Meta) == 0 {
		manifest.Meta = nil
	}
	if err := manifest.Validate(); err != nil {
		return AOSManifest{}, fmt.Errorf("per: compiled LISPAI-AOS manifest: %w", err)
	}
	return manifest, nil
}

func compileAOSFlow(manifest *AOSManifest, parts []LispValue) error {
	if len(parts) < 2 {
		return fmt.Errorf("%w: (flow name ...)", ErrInvalidConfig)
	}
	name, err := aosAtom(parts[1])
	if err != nil {
		return err
	}
	manifest.Name = name
	for _, raw := range parts[2:] {
		form, ok := raw.(LispList)
		if !ok {
			return fmt.Errorf("%w: flow clauses must be lists", ErrInvalidConfig)
		}
		clause := form.Elements()
		if len(clause) == 0 {
			return fmt.Errorf("%w: empty flow clause", ErrInvalidConfig)
		}
		head := symbolName(clause[0])
		switch head {
		case "version":
			manifest.Version, err = aosRequiredAtom(clause, 1, "flow version")
		case "desc", "description":
			manifest.Description, err = aosRequiredAtom(clause, 1, "flow description")
		case "orge":
			organism, surface, compileErr := compileAOSOrganism(clause)
			if compileErr != nil { return compileErr }
			manifest.Organisms = append(manifest.Organisms, organism)
			if surface != nil {
				manifest.Surfaces[organism.OID] = *surface
				if manifest.SurfaceOID == "" { manifest.SurfaceOID = organism.OID }
			}
		case "assemble", "use":
			for _, item := range clause[1:] {
				name, atomErr := aosAtom(item); if atomErr != nil { return atomErr }
				manifest.Assemble = append(manifest.Assemble, aosOID(name))
			}
		case "surface":
			value, atomErr := aosRequiredAtom(clause, 1, "surface")
			if atomErr != nil { return atomErr }
			manifest.SurfaceOID = aosOID(value)
		case "bind":
			if len(clause) < 4 || len(clause) > 5 {
				return fmt.Errorf("%w: (bind consumer provider contract [version])", ErrInvalidConfig)
			}
			consumer, e1 := aosAtom(clause[1]); provider, e2 := aosAtom(clause[2]); contract, e3 := aosAtom(clause[3])
			if e1 != nil || e2 != nil || e3 != nil { return fmt.Errorf("%w: invalid bind declaration", ErrInvalidConfig) }
			version := "1.0"
			if len(clause) == 5 { version, err = aosAtom(clause[4]); if err != nil { return err } }
			manifest.Binds = append(manifest.Binds, AOSContractBind{Consumer:aosOID(consumer), Provider:aosOID(provider), Contract:contract, Version:version})
		case "test":
			test, testErr := compileAOSTest(clause)
			if testErr != nil { return testErr }
			manifest.Tests = append(manifest.Tests, test)
		case "deploy":
			target, deployErr := compileAOSDeploy(clause)
			if deployErr != nil { return deployErr }
			manifest.Deploy = target
		case "gene", "mind", "pulse":
			encoded, marshalErr := json.Marshal(clause[1:])
			if marshalErr != nil { return marshalErr }
			manifest.Meta["legacy."+head] = string(encoded)
		default:
			return fmt.Errorf("%w: unknown AOS flow directive %q", ErrInvalidConfig, head)
		}
		if err != nil { return err }
	}
	return nil
}

func compileAOSOrganism(parts []LispValue) (AOSOrganismDecl, *AOSUINode, error) {
	if len(parts) < 2 { return AOSOrganismDecl{}, nil, fmt.Errorf("%w: (orge name ...)", ErrInvalidConfig) }
	name, err := aosAtom(parts[1]); if err != nil { return AOSOrganismDecl{}, nil, err }
	organism := AOSOrganismDecl{OID:aosOID(name), Name:name, Version:"1.0.0", Kind:"ORGES", InitialState:make(map[string]json.RawMessage)}
	var surface *AOSUINode
	for _, raw := range parts[2:] {
		form, ok := raw.(LispList); if !ok { return AOSOrganismDecl{}, nil, fmt.Errorf("%w: orge clauses must be lists", ErrInvalidConfig) }
		clause := form.Elements(); if len(clause)==0 { return AOSOrganismDecl{}, nil, fmt.Errorf("%w: empty orge clause", ErrInvalidConfig) }
		head := symbolName(clause[0])
		switch head {
		case "kind":
			value, e := aosRequiredAtom(clause,1,"kind"); if e != nil { return organism,nil,e }; organism.Kind = strings.ToUpper(value)
		case "desc", "description":
			organism.Description, err = aosRequiredAtom(clause,1,"description")
		case "cap", "capabilities":
			for _, item := range clause[1:] { value,e:=aosAtom(item); if e!=nil{return organism,nil,e}; organism.Capabilities=append(organism.Capabilities,value) }
		case "goal", "goals":
			for _, item := range clause[1:] { value,e:=aosAtom(item); if e!=nil{return organism,nil,e}; organism.Goals=append(organism.Goals,value) }
		case "provides", "requires":
			if len(clause)<2 || len(clause)>3 { return organism,nil,fmt.Errorf("%w: (%s name [version])",ErrInvalidConfig,head) }
			name,e:=aosAtom(clause[1]); if e!=nil{return organism,nil,e}; version:="1.0"
			if len(clause)==3 { version,e=aosAtom(clause[2]); if e!=nil{return organism,nil,e} }
			organism.Contracts=append(organism.Contracts,AOSContractRef{Name:name,Version:version,Role:head})
		case "state":
			for _, stateRaw := range clause[1:] {
				state,ok:=stateRaw.(LispList); if !ok { return organism,nil,fmt.Errorf("%w: state entries must be (key value)",ErrInvalidConfig) }
				entry:=state.Elements(); if len(entry)!=2 { return organism,nil,fmt.Errorf("%w: state entries require key and value",ErrInvalidConfig) }
				key,e:=aosAtom(entry[0]); if e!=nil{return organism,nil,e}; value,e:=aosJSON(entry[1]); if e!=nil{return organism,nil,e}
				encoded,e:=json.Marshal(value); if e!=nil{return organism,nil,e}; organism.InitialState[key]=encoded
			}
		case "rule":
			rule,e:=compileAOSRule(clause); if e!=nil{return organism,nil,e}; organism.Rules=append(organism.Rules,rule)
		case "ui", "surface":
			nodes,e:=compileAOSUINodes(clause[1:]); if e!=nil{return organism,nil,e}
			var root AOSUINode
			if len(nodes)==1 { root=nodes[0] } else { root=AOSUINode{Type:"column",Kids:nodes} }
			surface=&root
			organism.Kind="UI"
			if organism.Meta==nil { organism.Meta=make(map[string]string) }; organism.Meta["ui"]="true"
		default:
			return organism,nil,fmt.Errorf("%w: unknown AOS orge directive %q",ErrInvalidConfig,head)
		}
		if err != nil { return organism,nil,err }
	}
	return organism,surface,nil
}

func compileAOSRule(parts []LispValue) (AOSRule,error) {
	if len(parts)<2 { return AOSRule{},fmt.Errorf("%w: rule requires an id",ErrInvalidConfig) }
	id,err:=aosAtom(parts[1]); if err!=nil{return AOSRule{},err}
	rule:=AOSRule{ID:id}
	for _,raw:=range parts[2:] {
		form,ok:=raw.(LispList); if !ok{return AOSRule{},fmt.Errorf("%w: rule clauses must be lists",ErrInvalidConfig)}
		clause:=form.Elements(); if len(clause)==0{continue}
		switch symbolName(clause[0]) {
		case "when":
			for _,conditionRaw:=range clause[1:] {
				condition,ok:=conditionRaw.(LispList); if !ok{return AOSRule{},fmt.Errorf("%w: rule condition must be a list",ErrInvalidConfig)}
				items:=condition.Elements(); if len(items)<2 || len(items)>3{return AOSRule{},fmt.Errorf("%w: invalid rule condition",ErrInvalidConfig)}
				op,e1:=aosAtom(items[0]); path,e2:=aosAtom(items[1]); if e1!=nil||e2!=nil{return AOSRule{},fmt.Errorf("%w: invalid rule condition",ErrInvalidConfig)}
				compiled:=AOSCondition{Op:op,Path:path}
				if len(items)==3 { value,e:=aosJSON(items[2]); if e!=nil{return AOSRule{},e}; compiled.Value,e=json.Marshal(value); if e!=nil{return AOSRule{},e} }
				rule.When=append(rule.When,compiled)
			}
		case "then":
			if len(clause)!=3{return AOSRule{},fmt.Errorf("%w: (then path value)",ErrInvalidConfig)}
			rule.ThenPath,err=aosAtom(clause[1]); if err!=nil{return AOSRule{},err}
			value,e:=aosJSON(clause[2]); if e!=nil{return AOSRule{},e}; rule.ThenValue,err=json.Marshal(value)
		case "indeterminate":
			if len(clause)!=2{return AOSRule{},fmt.Errorf("%w: (indeterminate value)",ErrInvalidConfig)}
			value,e:=aosJSON(clause[1]); if e!=nil{return AOSRule{},e}; rule.ThenOnIndeterminate,err=json.Marshal(value)
		default:
			return AOSRule{},fmt.Errorf("%w: unknown rule clause %q",ErrInvalidConfig,symbolName(clause[0]))
		}
		if err!=nil{return AOSRule{},err}
	}
	return rule,nil
}

func compileAOSTest(parts []LispValue)(AOSTestCase,error){
	if len(parts)<3{return AOSTestCase{},fmt.Errorf("%w: test requires name and assertion",ErrInvalidConfig)}
	name,err:=aosAtom(parts[1]); if err!=nil{return AOSTestCase{},err}
	assertion,ok:=parts[2].(LispList); if !ok{return AOSTestCase{},fmt.Errorf("%w: test assertion must be a list",ErrInvalidConfig)}
	items:=assertion.Elements(); if len(items)<2||len(items)>3{return AOSTestCase{},fmt.Errorf("%w: invalid test assertion",ErrInvalidConfig)}
	op,e1:=aosAtom(items[0]); path,e2:=aosAtom(items[1]); if e1!=nil||e2!=nil{return AOSTestCase{},fmt.Errorf("%w: invalid test assertion",ErrInvalidConfig)}
	if op=="exists"||op=="missing" { return AOSTestCase{Name:name,Op:op,Path:path,Want:json.RawMessage("true")},nil }
	if len(items)!=3{return AOSTestCase{},fmt.Errorf("%w: test assertion %s requires value",ErrInvalidConfig,op)}
	value,e:=aosJSON(items[2]); if e!=nil{return AOSTestCase{},e}; encoded,e:=json.Marshal(value)
	return AOSTestCase{Name:name,Op:op,Path:path,Want:encoded},e
}

func compileAOSDeploy(parts []LispValue)(*AOSDeployTarget,error){
	target:=&AOSDeployTarget{Name:"web",Devices:[]string{"mobile","tablet","desktop"}}
	if len(parts)>1 { value,e:=aosAtom(parts[1]); if e!=nil{return nil,e}; target.Name=value }
	for _,raw:=range parts[2:] {
		form,ok:=raw.(LispList); if !ok{return nil,fmt.Errorf("%w: deploy clauses must be lists",ErrInvalidConfig)}
		items:=form.Elements(); if len(items)==0{continue}
		switch symbolName(items[0]){
		case "devices":
			target.Devices=nil
			for _,item:=range items[1:] { value,e:=aosAtom(item); if e!=nil{return nil,e}; target.Devices=append(target.Devices,value) }
		case "out":
			value,e:=aosRequiredAtom(items,1,"deploy out"); if e!=nil{return nil,e}; target.OutDir=value
		default:
			return nil,fmt.Errorf("%w: unknown deploy clause %q",ErrInvalidConfig,symbolName(items[0]))
		}
	}
	return target,nil
}

func compileAOSUINodes(items []LispValue)([]AOSUINode,error){
	out:=make([]AOSUINode,0,len(items))
	for _,raw:=range items {
		form,ok:=raw.(LispList); if !ok{return nil,fmt.Errorf("%w: UI nodes must be lists",ErrInvalidConfig)}
		parts:=form.Elements(); if len(parts)==0{return nil,fmt.Errorf("%w: empty UI node",ErrInvalidConfig)}
		kind:=strings.ToLower(symbolName(parts[0]))
		allowed := map[string]bool{
			"column": true, "row": true, "label": true, "text": true, "button": true,
			"badge": true, "panel": true, "card": true, "field": true, "input": true,
			"drawer": true, "stack": true, "tabs": true, "top-tabs": true, "bottom-tabs": true,
			"tab": true, "splash": true, "blob": true, "image": true, "qr": true,
			"file": true, "file-picker": true, "gradient": true, "doclist": true,
			"spacer": true, "metric": true, "list": true, "table": true, "nav": true,
			"hero": true, "api": true, "api-post": true, "rest-consumer": true,
			"pulse-consumer": true, "login-token": true, "auth-gate": true,
			"role-badge": true, "theme": true, "set-prop": true, "gene": true,
			"agent": true, "rootcid": true, "mind-note": true, "log": true,
			"carousel": true, "loader": true, "load-indicator": true, "progress": true,
			"file-browser": true, "image-browser": true, "view-agent": true,
			"nav-link": true, "zyrion-filter": true, "mcp-agent": true,
			"architecture": true, "persist": true, "ipfs": true,
		}
		if !allowed[kind] {
			return nil, fmt.Errorf("%w: unknown AOS UI node %q", ErrInvalidConfig, kind)
		}
		dataAttributes := map[string]bool{
			"on-click": true, "action": true, "state": true, "items": true,
			"route": true, "detailstate": true, "routestate": true, "querystate": true,
			"bodystate": true, "bindpath": true, "url": true, "method": true,
			"headers": true, "role": true, "min-role": true, "primary": true,
			"secondary": true, "title": true, "placeholder": true, "value": true,
			"disabled": true, "required": true, "visible": true, "if": true,
			"class": true, "id": true, "key": true, "name": true, "target": true,
			"source": true, "token": true, "href": true, "path": true, "query": true,
			"body": true, "keys": true, "default": true, "options": true, "min": true,
			"max": true, "step": true, "format": true, "icon": true, "label": true,
			"empty": true, "animated": true, "selectstate": true, "itemtitle": true,
			"itemsubtitle": true, "itemmeta": true, "persist": true, "event": true,
			"content": true, "accept": true, "type": true, "emit": true, "pulse": true,
		}
		node:=AOSUINode{Type:kind}
		start:=1
		if len(parts)>1 { if _,isList:=parts[1].(LispList);!isList { node.Text,_=aosAtom(parts[1]); start=2 } }
		for _,rawAttr:=range parts[start:] {
			attr,ok:=rawAttr.(LispList); if !ok{return nil,fmt.Errorf("%w: UI attributes must be lists",ErrInvalidConfig)}
			a:=attr.Elements(); if len(a)==0{continue}; key:=strings.ToLower(symbolName(a[0]))
			value:=""; if len(a)>1 { value,_=aosAtom(a[1]) }
			switch key {
			case "emit","pulse": node.Emit=value
			case "bind": node.Bind=value
			case "src","accept": node.Src=value
			case "style": node.Style=value
			case "text": node.Text=value
			case "props":
				if len(a) > 1 {
					if node.Props == nil {
						node.Props = make(map[string]string)
					}
					for _, propRaw := range a[1:] {
						prop, ok := propRaw.(LispList)
						if !ok {
							return nil, fmt.Errorf("%w: invalid UI prop", ErrInvalidConfig)
						}
						pv := prop.Elements()
						if len(pv) != 2 {
							return nil, fmt.Errorf("%w: UI prop requires key/value", ErrInvalidConfig)
						}
						pk, e1 := aosAtom(pv[0])
						pval, e2 := aosAtom(pv[1])
						if e1 != nil || e2 != nil {
							return nil, fmt.Errorf("%w: invalid UI prop", ErrInvalidConfig)
						}
						node.Props[strings.ToLower(pk)] = pval
					}
				}
			case "padding","margin","gap","radius","color","bg","background","width","height","fontsize","font-size","weight","opacity","border","shadow","align","justify":
				if len(a)<2{return nil,fmt.Errorf("%w: UI property %s requires a value",ErrInvalidConfig,key)}
				if node.Props==nil{node.Props=make(map[string]string)};node.Props[key]=value
			default:
				if allowed[key] {
					children, childErr := compileAOSUINodes([]LispValue{rawAttr})
					if childErr != nil {
						return nil, childErr
					}
					node.Kids = append(node.Kids, children...)
					continue
				}
				if !dataAttributes[key] || len(a) < 2 {
					return nil, fmt.Errorf("%w: unsupported UI attribute %q on %s", ErrInvalidConfig, key, kind)
				}
				var encoded string
				var formatErr error
				if len(a) == 2 {
					encoded, formatErr = FormatLispValue(a[1])
				} else {
					attributeValue, listErr := NewLispList(a[1:]...)
					if listErr != nil {
						return nil, listErr
					}
					encoded, formatErr = FormatLispValue(attributeValue)
				}
				if formatErr != nil {
					return nil, formatErr
				}
				if node.Props == nil {
					node.Props = make(map[string]string)
				}
				node.Props[key] = encoded
			}
		}
		if kind=="file-picker"{node.Type="file"}
		out=append(out,node)
	}
	return out,nil
}

func aosJSON(value LispValue)(any,error){
	switch v:=value.(type){
	case LispString:return v.Value(),nil
	case LispInteger:return v.Value(),nil
	case LispNil:return nil,nil
	case LispSymbol:
		switch v.Name(){case "true":return true,nil;case "false":return false,nil;case "null":return nil,nil}
		if number,err:=strconv.ParseFloat(v.Name(),64);err==nil{return number,nil}
		return v.Name(),nil
	case LispList:
		items:=v.Elements(); out:=make([]any,len(items)); for i,item:=range items{converted,err:=aosJSON(item);if err!=nil{return nil,err};out[i]=converted};return out,nil
	default:return nil,fmt.Errorf("%w: unsupported AOS value %T",ErrInvalidConfig,value)
	}
}

func aosAtom(value LispValue)(string,error){
	switch v:=value.(type){
	case LispSymbol:return v.Name(),nil
	case LispString:return v.Value(),nil
	case LispInteger:return strconv.FormatInt(v.Value(),10),nil
	default:return "",fmt.Errorf("%w: expected AOS atom, got %T",ErrInvalidConfig,value)
	}
}
func aosRequiredAtom(parts []LispValue,index int,field string)(string,error){
	if len(parts)<=index{return "",fmt.Errorf("%w: missing %s",ErrInvalidConfig,field)}
	value,err:=aosAtom(parts[index]);if err!=nil{return "",err};if strings.TrimSpace(value)==""{return "",fmt.Errorf("%w: empty %s",ErrInvalidConfig,field)};return value,nil
}
func symbolName(value LispValue)string{if symbol,ok:=value.(LispSymbol);ok{return symbol.Name()};return ""}
func aosOID(name string)string{
	normalized:=strings.ToLower(strings.TrimSpace(name));normalized=strings.ReplaceAll(normalized," ","-")
	if strings.HasPrefix(normalized,"alset:org:"){return normalized}
	return "alset:org:"+normalized+":1"
}
