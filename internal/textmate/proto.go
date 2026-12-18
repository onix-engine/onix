package textmate

// Proto keywords are legal identifiers. Keep the expected name across
// whitespace, comments and line breaks, e.g. "string /* ... */ message = 1".
type protoContext struct {
	next   kind
	inEnum bool
}

func (p *protoContext) word(word string, k kind) kind {
	if p.next != plain {
		return p.next
	}
	if k != keyword {
		if p.inEnum {
			return constant
		}
		p.next = property
		if k == plain {
			return namedType
		}
		return k
	}
	switch word {
	case "enum":
		p.inEnum = true
		p.next = namedType
	case "message", "service", "group", "extend":
		p.next = namedType
	case "package":
		p.next = modulePath
	case "rpc":
		p.next = function
	case "oneof":
		p.next = property
	case "option":
		p.next = attribute
	}
	return keyword
}

func (p *protoContext) separator(c byte) {
	switch c {
	case '}':
		*p = protoContext{}
	case ';':
		p.next = plain
	case '(', ')':
		if p.next != attribute {
			p.next = plain
		}
	case '=', ':':
		p.next = constant
	case '[':
		p.next = attribute
	case '>':
		p.next = property
	case '{', ',':
		if p.next == constant {
			p.next = attribute
		} else {
			p.next = plain
		}
	case '.':
		// A qualified field type continues past the dot.
		if p.next == property {
			p.next = plain
		}
	}
}
