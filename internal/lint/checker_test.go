package lint

import (
	"fmt"
	"strings"
	"testing"

	"github.com/thingsdb/ThingsLint/internal/schema"
)

func testInterfaces() *schema.Interfaces {
	return &schema.Interfaces{
		Builtins: loadTestBuiltins(),
		// ... existing Root, Types, Enums, etc.
	}
}

func TestCheckAll_WSEInNonWSE(t *testing.T) {
	ifaces := testInterfaces()
	sources := []schema.Source{
		{
			Name:   "procedure:read_only",
			Code:   `set_env('k'); 'ok';`,
			IsFile: false,
		},
	}

	diags := CheckAll(ifaces, sources)
	found := false
	for _, d := range diags {
		if strings.Contains(d.Message, "cannot call wse 'set_env'") &&
			strings.Contains(d.Message, "append '!'") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected wse-in-non-wse diagnostic with '!' suggestion, got: %+v", diags)
	}
}

func TestCheckAll_UnknownProperty(t *testing.T) {
	ifaces := testInterfaces()
	sources := []schema.Source{
		{
			Name:   "type:User.get_name",
			Code:   `this.nmae;`,
			IsFile: false,
		},
	}

	diags := CheckAll(ifaces, sources)
	found := false
	for _, d := range diags {
		if strings.Contains(d.Message, "unknown property 'nmae'") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected unknown property diagnostic, got: %+v", diags)
	}
}

func TestCheckAll_ProcedureReturnMismatch(t *testing.T) {
	ifaces := testInterfaces()
	sources := []schema.Source{
		{
			Name:   "procedure:read_only",
			Code:   `42;`,
			IsFile: false,
		},
	}

	diags := CheckAll(ifaces, sources)
	found := false
	for _, d := range diags {
		if strings.Contains(d.Message, "return type mismatch: expected str, got int") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected return type mismatch diagnostic, got: %+v", diags)
	}
}

func TestCheckAll_WPOInstantiation(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.WPOTypes = map[string]*schema.TypeDef{
		"UserPublic": {
			Fields: map[string]string{"name": "str"},
		},
	}
	sources := []schema.Source{
		{
			Name:   "query.ti",
			Code:   `UserPublic{name: 'Alice'};`,
			IsFile: true,
		},
	}

	diags := CheckAll(ifaces, sources)
	found := false
	for _, d := range diags {
		if strings.Contains(d.Message, "cannot instantiate wrap-only type 'UserPublic'") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected WPO instantiation diagnostic, got: %+v", diags)
	}
}

func TestCheckAll_TypeAndEnumLiteralValidation(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Enums = map[string]*schema.EnumDef{
		"Role": {
			Members: map[string]any{
				"ADMIN":  "admin",
				"MEMBER": "member",
			},
		},
	}

	sources := []schema.Source{
		{
			Name:   "query.ti",
			Code:   `User{name: 'Alice', nmae: 'Typo'}; Role{SUPERUSER};`,
			IsFile: true,
		},
	}

	diags := CheckAll(ifaces, sources)
	var gotField, gotMember bool
	for _, d := range diags {
		if strings.Contains(d.Message, "unknown property 'nmae' on type 'User'") {
			gotField = true
		}
		if strings.Contains(d.Message, "unknown member 'SUPERUSER' on enum 'Role'") {
			gotMember = true
		}
	}
	if !gotField {
		t.Errorf("expected unknown field diagnostic, got: %+v", diags)
	}
	if !gotMember {
		t.Errorf("expected unknown enum member diagnostic, got: %+v", diags)
	}
}

func TestCheckAll_WrapTarget(t *testing.T) {
	ifaces := testInterfaces()
	if ifaces.Builtins == nil {
		ifaces.Builtins = &schema.Builtins{}
	}
	if ifaces.Builtins.Types == nil {
		ifaces.Builtins.Types = make(map[string]*schema.BuiltinType)
	}
	if ifaces.Builtins.Types["typed"] == nil {
		ifaces.Builtins.Types["typed"] = &schema.BuiltinType{
			Methods: make(map[string]*schema.Callable),
		}
	}
	ifaces.Builtins.Types["typed"].Methods["wrap"] = &schema.Callable{
		Name:    "wrap",
		Returns: "thing",
		Params:  []schema.Param{{Name: "type", Type: "str"}},
	}

	ifaces.WPOTypes = map[string]*schema.TypeDef{
		"UserPublic": {
			Fields: map[string]string{"name": "str"},
		},
	}

	sources := []schema.Source{
		{
			Name:   "query.ti",
			Code:   `u = User{name: 'Alice'}; u.wrap('UserPublic'); u.wrap('UserPublc');`,
			IsFile: true,
		},
	}

	diags := CheckAll(ifaces, sources)
	var gotBad bool
	for _, d := range diags {
		if strings.Contains(d.Message, "unknown wrap target type 'UserPublic'") {
			t.Errorf("unexpected error for valid WPO type: %+v", d)
		}
		if strings.Contains(d.Message, "unknown wrap target type 'UserPublc'") {
			gotBad = true
		}
	}
	if !gotBad {
		t.Fatalf("expected unknown wrap target diagnostic for 'UserPublc', got: %+v", diags)
	}
}

func TestCheckAll_ClosureParamInference(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Types["Root"] = &schema.TypeDef{
		Fields: map[string]string{
			"users": "list<User>",
		},
		Methods: map[string]*schema.Callable{
			"find_user": {},
		},
	}
	ifaces.Builtins = &schema.Builtins{
		Types: map[string]*schema.BuiltinType{
			"list": {
				Methods: map[string]*schema.Callable{
					"find": {
						Params: []schema.Param{{Name: "closure", Type: "closure"}},
					},
					"each": {
						Params: []schema.Param{{Name: "closure", Type: "closure"}},
					},
				},
			},
		},
	}

	sources := []schema.Source{
		{
			Name: "type:Root.find_user",
			Code: `|| {
				this.users.find(|u| u.name == 'Alice');
				this.users.find(|u| u.nmae == 'Alice');
				this.users.each(|u, i| u.name);
				this.users.find(|u: SomeOther| u.name);
			}`,
		},
	}

	diags := CheckAll(ifaces, sources)
	var gotTypo bool
	for _, d := range diags {
		if strings.Contains(d.Message, "unknown property 'nmae' on type 'User'") {
			gotTypo = true
		}
		if strings.Contains(d.Message, "unknown property 'name' on type 'User'") {
			t.Errorf("unexpected error for valid inferred property: %+v", d)
		}
	}
	if !gotTypo {
		t.Fatalf("expected unknown property 'nmae' diagnostic, got: %+v", diags)
	}
}

func TestCheckAll_ClosureParamInference_Dict(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Types["User"] = &schema.TypeDef{
		Fields: map[string]string{
			"name": "str",
		},
	}
	ifaces.Types["Root"] = &schema.TypeDef{
		Fields: map[string]string{
			"users_by_id": "dict<str:User>",
		},
		Methods: map[string]*schema.Callable{
			"inspect_dict": {},
		},
	}
	ifaces.Builtins = &schema.Builtins{
		Types: map[string]*schema.BuiltinType{
			"dict": {
				Methods: map[string]*schema.Callable{
					"map": {
						Params: []schema.Param{{Name: "closure", Type: "closure"}},
					},
					"each": {
						Params: []schema.Param{{Name: "closure", Type: "closure"}},
					},
				},
			},
		},
	}

	sources := []schema.Source{
		{
			Name: "type:Root.inspect_dict",
			Code: `|| {
				// valid: k inferred as str, v inferred as User
				this.users_by_id.map(|k, v| v.name);
				// invalid: unknown property on inferred User value
				this.users_by_id.each(|k, v| v.nmae);
				// explicit hint overrides default for v
				this.users_by_id.map(|k, v: SomeOther| v.name);
			}`,
		},
	}

	diags := CheckAll(ifaces, sources)
	var gotTypo bool
	for _, d := range diags {
		if strings.Contains(d.Message, "unknown property 'nmae' on type 'User'") {
			gotTypo = true
		}
		if strings.Contains(d.Message, "unknown property 'name' on type 'User'") {
			t.Errorf("unexpected error for valid inferred property: %+v", d)
		}
	}
	if !gotTypo {
		t.Fatalf("expected unknown property 'nmae' diagnostic on dict value, got: %+v", diags)
	}
}

func TestCheckAll_ClosureParamInference_SetAndThing(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Types["User"] = &schema.TypeDef{
		Fields: map[string]string{
			"name": "str",
		},
	}
	ifaces.Types["Root"] = &schema.TypeDef{
		Fields: map[string]string{
			"user_set": "set<User>",
			"meta":     "thing",
		},
		Methods: map[string]*schema.Callable{
			"inspect_set_and_thing": {},
		},
	}
	ifaces.Builtins = &schema.Builtins{
		Types: map[string]*schema.BuiltinType{
			"set": {
				Methods: map[string]*schema.Callable{
					"find": {
						Params: []schema.Param{{Name: "closure", Type: "closure"}},
					},
					"each": {
						Params: []schema.Param{{Name: "closure", Type: "closure"}},
					},
				},
			},
			"thing": {
				Methods: map[string]*schema.Callable{
					"each": {
						Params: []schema.Param{{Name: "closure", Type: "closure"}},
					},
				},
			},
		},
	}

	sources := []schema.Source{
		{
			Name: "type:Root.inspect_set_and_thing",
			Code: `|| {
				// valid: v inferred as User
				this.user_set.find(|v| v.name == 'Alice');
				// invalid: unknown property on inferred User element
				this.user_set.each(|v| v.nmae);
				// explicit hint overrides default for v
				this.user_set.find(|v: SomeOther| v.name);
				// valid: k inferred as str, v inferred as any
				this.meta.each(|k, v| k);
				// invalid: unknown method on inferred str key
				this.meta.each(|k, v| k.not_a_str_method());
			}`,
		},
	}

	diags := CheckAll(ifaces, sources)
	var gotSetTypo, gotThingKeyErr bool
	for _, d := range diags {
		if strings.Contains(d.Message, "unknown property 'nmae' on type 'User'") {
			gotSetTypo = true
		}
		if strings.Contains(d.Message, "unknown method 'not_a_str_method' on type 'str'") {
			gotThingKeyErr = true
		}
		if strings.Contains(d.Message, "unknown property 'name' on type 'User'") {
			t.Errorf("unexpected error for valid inferred property: %+v", d)
		}
	}
	if !gotSetTypo {
		t.Fatalf("expected unknown property 'nmae' diagnostic on set<User>, got: %+v", diags)
	}
	if !gotThingKeyErr {
		t.Fatalf("expected unknown method 'not_a_str_method' on inferred str key for thing, got: %+v", diags)
	}
}

func TestCheckAll_VariadicPush(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Types["Root"] = &schema.TypeDef{
		Fields: map[string]string{
			"nums": "list<int>",
		},
		Methods: map[string]*schema.Callable{
			"test_push": {},
		},
	}
	ifaces.Builtins = &schema.Builtins{
		Types: map[string]*schema.BuiltinType{
			"list": {
				Methods: map[string]*schema.Callable{
					"push": {
						Params: []schema.Param{
							{Name: "value", Type: "T", Optional: false, Variadic: true},
						},
						Returns: "list<T>",
					},
				},
			},
		},
	}

	sources := []schema.Source{
		{
			Name: "type:Root.test_push",
			Code: `|| {
				// invalid: 0 args when Optional is false
				this.nums.push();
				// valid: 1 arg
				this.nums.push(1);
				// valid: multiple variadic args
				this.nums.push(1, 2, 3, 4);
				// invalid: wrong type on later variadic arg
				this.nums.push(1, 'two', 3);
			}`,
		},
	}

	diags := CheckAll(ifaces, sources)
	var gotTooFew, gotWrongType bool
	for _, d := range diags {
		if strings.Contains(d.Message, "'push' expects at least 1 argument(s), got 0") {
			gotTooFew = true
		}
		if strings.Contains(d.Message, "'push' argument 2") && strings.Contains(d.Message, "str") {
			gotWrongType = true
		}
	}
	if !gotTooFew {
		t.Fatalf("expected too-few args diagnostic for push(), got: %+v", diags)
	}
	if !gotWrongType {
		t.Fatalf("expected type mismatch diagnostic for push(1, 'two', 3), got: %+v", diags)
	}
}

func TestCheckAll_SpecializeElemType(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Types["User"] = &schema.TypeDef{
		Fields: map[string]string{
			"name": "str",
		},
	}
	ifaces.Types["Root"] = &schema.TypeDef{
		Fields: map[string]string{
			"users":    "list<User>",
			"user_set": "set<User>",
			"items":    "list",
		},
		Methods: map[string]*schema.Callable{
			"test_specialize": {},
		},
	}
	ifaces.Builtins = &schema.Builtins{
		Types: map[string]*schema.BuiltinType{
			"list": {
				Methods: map[string]*schema.Callable{
					"push": {
						Params: []schema.Param{
							{Name: "item", Type: "any", Variadic: true},
						},
					},
					"unshift": {
						Params: []schema.Param{
							{Name: "item", Type: "any", Variadic: true},
						},
					},
				},
			},
			"set": {
				Methods: map[string]*schema.Callable{
					"add": {
						Params: []schema.Param{
							{Name: "item", Type: "any", Variadic: true},
						},
					},
				},
			},
		},
	}

	sources := []schema.Source{
		{
			Name: "type:Root.test_specialize",
			Code: `|| {
				// valid: User on list<User>
				this.users.push(User{name: 'Alice'});
				// invalid: int on list<User>
				this.users.push(1);
				// invalid: int on list<User>.unshift
				this.users.unshift(1);
				// invalid: int on set<User>.add
				this.user_set.add(1);
				// valid: unrestricted list still accepts any
				this.items.push(1, 'two');
			}`,
		},
	}

	diags := CheckAll(ifaces, sources)
	var gotListPush, gotListUnshift, gotSetAdd bool
	for _, d := range diags {
		if strings.Contains(d.Message, "'push' argument 1") && strings.Contains(d.Message, "expected User, got int") {
			gotListPush = true
		}
		if strings.Contains(d.Message, "'unshift' argument 1") && strings.Contains(d.Message, "expected User, got int") {
			gotListUnshift = true
		}
		if strings.Contains(d.Message, "'add' argument 1") && strings.Contains(d.Message, "expected User, got int") {
			gotSetAdd = true
		}
		if strings.Contains(d.Message, "'items'") || strings.Contains(d.Message, "expected User, got User") {
			t.Errorf("unexpected diagnostic for valid call: %+v", d)
		}
	}
	if !gotListPush {
		t.Errorf("expected push type mismatch on list<User>, got: %+v", diags)
	}
	if !gotListUnshift {
		t.Errorf("expected unshift type mismatch on list<User>, got: %+v", diags)
	}
	if !gotSetAdd {
		t.Errorf("expected add type mismatch on set<User>, got: %+v", diags)
	}
}

func TestCheckAll_RootType(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{
		Kind: "type",
		Name: "Root",
	}
	ifaces.Types["User"] = &schema.TypeDef{
		Fields: map[string]string{
			"name": "str",
		},
	}
	ifaces.Types["Root"] = &schema.TypeDef{
		Fields: map[string]string{
			"users": "list<User>",
		},
	}
	ifaces.Builtins = &schema.Builtins{
		Types: map[string]*schema.BuiltinType{
			"list": {
				Methods: map[string]*schema.Callable{
					"push": {
						Params: []schema.Param{
							{Name: "item", Type: "any", Variadic: true},
						},
					},
				},
			},
		},
	}

	sources := []schema.Source{
		{
			Name: "query.ti",
			Code: `
				// invalid: unknown property on Root
				.userss;
				// invalid: int on list<User>
				.users.push(1);
				// valid: User on list<User>
				.users.push(User{name: 'Alice'});
			`,
		},
	}

	diags := CheckAll(ifaces, sources)
	var gotUnknownProp, gotPushErr bool
	for _, d := range diags {
		if strings.Contains(d.Message, "unknown property 'userss' on type 'Root'") {
			gotUnknownProp = true
		}
		if strings.Contains(d.Message, "'push' argument 1") && strings.Contains(d.Message, "expected User, got int") {
			gotPushErr = true
		}
	}
	if !gotUnknownProp {
		t.Errorf("expected unknown property 'userss' on Root, got: %+v", diags)
	}
	if !gotPushErr {
		t.Errorf("expected push type mismatch on .users.push(1), got: %+v", diags)
	}
}

func TestCheckAll_RootRestrictedThing(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{
		Kind: "thing",
		Type: "User",
	}
	ifaces.Types["User"] = &schema.TypeDef{
		Fields: map[string]string{
			"name": "str",
		},
	}

	sources := []schema.Source{
		{
			Name: "query.ti",
			Code: `
				// valid: arbitrary key allowed on restricted thing, value is User
				.alice.name;
				// invalid: unknown property on User value
				.alice.nmae;
			`,
		},
	}

	diags := CheckAll(ifaces, sources)
	var gotUserTypo bool
	for _, d := range diags {
		if strings.Contains(d.Message, "unknown property 'nmae' on type 'User'") {
			gotUserTypo = true
		}
		if strings.Contains(d.Message, "unknown property 'alice'") {
			t.Errorf("unexpected unknown property error for restricted root key 'alice': %+v", d)
		}
		if strings.Contains(d.Message, "unknown property 'name' on type 'User'") {
			t.Errorf("unexpected error for valid property 'name' on User: %+v", d)
		}
	}
	if !gotUserTypo {
		t.Fatalf("expected unknown property 'nmae' on type 'User', got: %+v", diags)
	}
}

func TestCheckAll_RootNormalThing(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{
		Kind: "thing",
		Keys: map[string]string{
			"users": "list<User>",
		},
	}
	ifaces.Types["User"] = &schema.TypeDef{
		Fields: map[string]string{
			"name": "str",
		},
	}
	ifaces.Builtins = &schema.Builtins{
		Types: map[string]*schema.BuiltinType{
			"list": {
				Methods: map[string]*schema.Callable{
					"push": {
						Params: []schema.Param{
							{Name: "item", Type: "any", Variadic: true},
						},
					},
				},
			},
		},
	}

	sources := []schema.Source{
		{
			Name: "query.ti",
			Code: `
				// invalid: unknown key on normal root thing
				.userss;
				// invalid: int on list<User>
				.users.push(1);
				// valid: User on list<User>
				.users.push(User{name: 'Alice'});
			`,
		},
	}

	diags := CheckAll(ifaces, sources)
	var gotUnknownKey, gotPushErr bool
	for _, d := range diags {
		if strings.Contains(d.Message, "unknown property 'userss'") {
			gotUnknownKey = true
		}
		if strings.Contains(d.Message, "'push' argument 1") && strings.Contains(d.Message, "expected User, got int") {
			gotPushErr = true
		}
	}
	if !gotUnknownKey {
		t.Errorf("expected unknown property 'userss' on normal root thing, got: %+v", diags)
	}
	if !gotPushErr {
		t.Errorf("expected push type mismatch on .users.push(1), got: %+v", diags)
	}
}

func TestCheckAll_BinOps(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{
		Kind: "thing",
		Keys: map[string]string{
			"a": "set<int>",
			"b": "set<int>",
		},
	}

	sources := []schema.Source{
		{
			Name: "query.ti",
			Code: `
				// invalid arithmetic & list addition
				6 + "f";
				[1] + [2];
				.a + .b;

				// invalid bitwise & comparison
				1 << "a";
				1 < "a";

				// valid arithmetic
				6 + 2;
				6 + 2.5;
				"a" + "b";
				"a" * 3;
				10 / 2;
				10 % 3;

				// valid bitwise
				1 & 2;
				1 | 2;
				1 ^ 2;
				1 << 2;

				// valid set operations
				.a | .b;
				.a & .b;
				.a - .b;
				.a ^ .b;
				.a <= .b;
				.a < .b;
				.a >= .b;
				.a > .b;

				// valid universal comparisons / logical ops
				6 == "f";
				6 != "f";
				6 <=> "f";
				true && false;
				true || false;
			`,
		},
	}

	diags := CheckAll(ifaces, sources)

	want := []string{
		"`+` not supported between `int` and `str`",
		"`+` not supported between `list<int>` and `list<int>`",
		"`+` not supported between `set<int>` and `set<int>`",
		"`<<` not supported between `int` and `str`",
		"`<` not supported between `int` and `str`",
	}

	found := make(map[string]bool, len(want))
	for _, d := range diags {
		matched := false
		for _, w := range want {
			if strings.Contains(d.Message, w) {
				found[w] = true
				matched = true
			}
		}
		if !matched {
			t.Errorf("unexpected diagnostic: %+v", d)
		}
	}

	for _, w := range want {
		if !found[w] {
			t.Errorf("missing expected diagnostic %q (got: %+v)", w, diags)
		}
	}
}

func TestCheckAll_IndexElemType(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{
		Kind: "thing",
		Keys: map[string]string{
			"users":    "list<User>",
			"user_map": "dict<str:User>",
			"items":    "list",
		},
	}
	ifaces.Types["User"] = &schema.TypeDef{
		Fields: map[string]string{
			"name": "str",
		},
	}
	ifaces.Builtins = &schema.Builtins{
		Types: map[string]*schema.BuiltinType{
			"list": {
				Methods: map[string]*schema.Callable{
					"push": {
						Params: []schema.Param{
							{Name: "item", Type: "any", Variadic: true},
						},
					},
				},
			},
		},
	}

	sources := []schema.Source{
		{
			Name: "query.ti",
			Code: `
				// valid: list<User>[0] -> User
				.users[0].name;
				// invalid: unknown property on User
				.users[0].nmae;

				// valid: slice keeps list<User>
				.users[0:2].push(User{name: 'Alice'});
				// invalid: slice keeps list<User>, so push(1) fails
				.users[0:2].push(1);

				// valid: dict<str:User>["alice"] -> User
				.user_map["alice"].name;
				// invalid: unknown property on User
				.user_map["alice"].age;

				// valid: untyped list falls back to "" (no false positive)
				.items[0].anything;
			`,
		},
	}

	diags := CheckAll(ifaces, sources)

	want := []string{
		"unknown property 'nmae' on type 'User'",
		"expected User, got int",
		"unknown property 'age' on type 'User'",
	}

	found := make(map[string]bool, len(want))
	for _, d := range diags {
		matched := false
		for _, w := range want {
			if strings.Contains(d.Message, w) {
				found[w] = true
				matched = true
			}
		}
		if !matched {
			t.Errorf("unexpected diagnostic: %+v", d)
		}
	}

	for _, w := range want {
		if !found[w] {
			t.Errorf("missing expected diagnostic %q (got: %+v)", w, diags)
		}
	}
}

func TestCheckAll_WSE(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{
		Kind: "thing",
		Keys: map[string]string{
			"users": "list<int>",
		},
	}
	ifaces.Builtins = &schema.Builtins{
		Functions: map[string]*schema.Callable{
			"wse": {WSE: true},
			"future": {
				Params: []schema.Param{
					{Name: "closure", Type: "closure"},
				},
			},
		},
		Types: map[string]*schema.BuiltinType{
			"list": {
				Methods: map[string]*schema.Callable{
					"push": {
						WSE: true,
						Params: []schema.Param{
							{Name: "item", Type: "any", Variadic: true},
						},
					},
				},
			},
		},
	}
	ifaces.Procedures = map[string]*schema.Callable{
		"create_user": {
			WSE: true,
			Params: []schema.Param{
				{Name: "name", Type: "str"},
			},
		},
		"read_only_proc": {
			WSE: false,
		},
		"wse_proc": {
			WSE: true,
		},
	}

	tests := []struct {
		name string
		src  schema.Source
		want []string
	}{
		{
			name: "local var push is not WSE and needs no bang",
			src: schema.Source{
				Name: "procedure:read_only_proc",
				Code: `
					arr = [1, 2];
					arr.push(3);
				`,
			},
			want: nil,
		},
		{
			name: "chained .users.push is WSE and needs no bang",
			src: schema.Source{
				Name: "query.ti",
				Code: `
					.users.push(1);
				`,
			},
			want: nil,
		},
		{
			name: "future callback (including nested) excludes WSE",
			src: schema.Source{
				Name: "procedure:read_only_proc",
				Code: `
					future(|| {
						future(|| {
							wse();
						});
						wse();
					});
				`,
			},
			want: nil,
		},
		{
			name: "custom WSE call satisfied by chained .users.push",
			src: schema.Source{
				Name: "query.ti",
				Code: `
					create_user("alice");
					.users.push(1);
				`,
			},
			want: nil,
		},
		{
			name: "non-WSE procedure calling custom WSE without bang",
			src: schema.Source{
				Name: "procedure:read_only_proc",
				Code: `
					create_user("alice");
				`,
			},
			want: []string{
				"cannot call wse 'create_user' inside non-wse procedure:read_only_proc",
			},
		},
		{
			name: "WSE procedure calling custom WSE without bang",
			src: schema.Source{
				Name: "procedure:wse_proc",
				Code: `
					create_user("alice");
				`,
			},
			want: []string{
				"'create_user' has side-effects (wse); missing '!'",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{tc.src})
			if len(tc.want) == 0 {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got: %+v", diags)
				}
				return
			}

			found := make(map[string]bool, len(tc.want))
			for _, d := range diags {
				matched := false
				for _, w := range tc.want {
					if strings.Contains(d.Message, w) {
						found[w] = true
						matched = true
					}
				}
				if !matched {
					t.Errorf("unexpected diagnostic: %+v", d)
				}
			}
			for _, w := range tc.want {
				if !found[w] {
					t.Errorf("missing expected diagnostic %q (got: %+v)", w, diags)
				}
			}
		})
	}
}

func TestCheckAll_ROFieldsAndIDField(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{
		Kind: "thing",
		Keys: map[string]string{
			"user": "User",
		},
	}
	ifaces.Types["User"] = &schema.TypeDef{
		Kind: "type",
		Name: "User",
		Fields: map[string]string{
			"id":     "int",
			"name":   "str",
			"email":  "str",
			"active": "bool",
		},
		ROFields: []string{"id", "email"},
		IDField:  "id",
	}

	tests := []struct {
		name string
		src  schema.Source
		want []string
	}{
		{
			name: "valid reads and math on id_field and ro_fields",
			src: schema.Source{
				Name: "query.ti",
				Code: `
					.user.id + 1;
					.user.email + "@example.com";
					.user.name = "Alice";
					.user.active = true;
				`,
			},
			want: nil,
		},
		{
			name: "cannot assign to ro_field",
			src: schema.Source{
				Name: "query.ti",
				Code: `
					.user.email = "bob@example.com";
				`,
			},
			want: []string{
				"cannot assign to read-only property 'email' on type 'User'",
			},
		},
		{
			name: "cannot assign or compound-assign to id_field",
			src: schema.Source{
				Name: "query.ti",
				Code: `
					.user.id = 42;
					.user.id += 1;
				`,
			},
			want: []string{
				"cannot assign to read-only property 'id' on type 'User'",
			},
		},
		{
			name: "cannot set id_field directly on type instantiation",
			src: schema.Source{
				Name: "query.ti",
				Code: `
					User{id: 1, name: "Alice", email: "a@b.com", active: true};
				`,
			},
			want: []string{
				"cannot set id field 'id' on type 'User' directly",
			},
		},
		{
			name: "can set regular ro_field on type instantiation",
			src: schema.Source{
				Name: "query.ti",
				Code: `
					User{name: "Alice", email: "a@b.com", active: true};
				`,
			},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{tc.src})
			if len(tc.want) == 0 {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got: %+v", diags)
				}
				return
			}

			found := make(map[string]bool, len(tc.want))
			for _, d := range diags {
				matched := false
				for _, w := range tc.want {
					if strings.Contains(d.Message, w) {
						found[w] = true
						matched = true
					}
				}
				if !matched {
					t.Errorf("unexpected diagnostic: %+v", d)
				}
			}
			for _, w := range tc.want {
				if !found[w] {
					t.Errorf("missing expected diagnostic %q (got: %+v)", w, diags)
				}
			}
		})
	}
}

func TestCheckAll_UnknownTypeInst(t *testing.T) {
	ifaces := &schema.Interfaces{
		Types: map[string]*schema.TypeDef{
			"Empty": {}, // nil Fields map — still a valid type
			"User": {
				Fields: map[string]string{"name": "str"},
			},
		},
		WPOTypes: map[string]*schema.TypeDef{
			"UserView": {Fields: map[string]string{"name": "str"}},
		},
		Enums: map[string]*schema.EnumDef{
			"Color": {Members: map[string]any{"Red": 1}},
		},
	}

	tests := []struct {
		name    string
		code    string
		wantSub string // empty means expect no diagnostics
	}{
		{
			name:    "unknown type reports error",
			code:    `RRR{};`,
			wantSub: "unknown type or enum 'RRR'",
		},
		{
			name:    "known type with nil fields is allowed",
			code:    `Empty{};`,
			wantSub: "",
		},
		{
			name:    "known type is allowed",
			code:    `User{name: "Alice"};`,
			wantSub: "",
		},
		{
			name:    "wrap-only type is rejected",
			code:    `UserView{};`,
			wantSub: "cannot instantiate wrap-only type 'UserView'",
		},
		{
			name:    "valid enum member is allowed",
			code:    `Color{Red};`,
			wantSub: "",
		},
		{
			name:    "empty enum is rejected",
			code:    `Color{};`,
			wantSub: "enum 'Color' requires a member name",
		},
		{
			name:    "unknown enum member is rejected",
			code:    `Color{Blue};`,
			wantSub: "unknown member 'Blue' on enum 'Color'",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
			if tc.wantSub == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %v", diags)
				}
				return
			}
			for _, d := range diags {
				if strings.Contains(d.Message, tc.wantSub) {
					return
				}
			}
			t.Fatalf("expected diagnostic containing %q, got %v", tc.wantSub, diags)
		})
	}
}

func TestCheckAll_TypedBuiltinsShadowCustomMethods(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"thing": {
					Methods: map[string]*schema.Callable{
						"len": {
							Returns: "int",
							Params:  nil,
						},
						"clear": {
							WSE:    true,
							Params: nil,
						},
					},
				},
				"typed": {
					Methods: map[string]*schema.Callable{
						"len": {
							Returns: "int",
							Params:  nil,
						},
						"assign": {
							WSE:     true,
							Returns: "nil",
							Params: []schema.Param{
								{Name: "other", Type: "thing"},
							},
						},
					},
				},
			},
		},
		Types: map[string]*schema.TypeDef{
			"User": {
				Fields: map[string]string{
					"name": "str",
				},
				Methods: map[string]*schema.Callable{
					// Shadowed by built-in typed.len() (expects 0 args, not 1)
					"len": {
						Returns: "str",
						Params: []schema.Param{
							{Name: "this", Type: "User"},
							{Name: "extra", Type: "int"},
						},
					},
					// Not shadowed — custom method should still work
					"greet": {
						Returns: "str",
						Params: []schema.Param{
							{Name: "this", Type: "User"},
							{Name: "prefix", Type: "str"},
						},
					},
				},
			},
		},
	}

	tests := []struct {
		name    string
		code    string
		wantSub string // empty means expect no diagnostics
	}{
		{
			name:    "built-in typed.len() wins with 0 args",
			code:    `u = User{name: "Alice"}; u.len();`,
			wantSub: "",
		},
		{
			name:    "custom len signature is shadowed by typed.len()",
			code:    `u = User{name: "Alice"}; u.len(1);`,
			wantSub: "'len' expects 0 argument(s), got 1",
		},
		{
			name:    "typed.assign() takes 1 arg and does not strip it as this",
			code:    `u = User{name: "Alice"}; u.assign({name: "Bob"});`,
			wantSub: "",
		},
		{
			name:    "thing-only method clear() is rejected on custom type",
			code:    `u = User{name: "Alice"}; u.clear();`,
			wantSub: "unknown method 'clear' on type 'User'",
		},
		{
			name:    "non-shadowed custom method still works",
			code:    `u = User{name: "Alice"}; u.greet("Hi");`,
			wantSub: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
			if tc.wantSub == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %v", diags)
				}
				return
			}
			for _, d := range diags {
				if strings.Contains(d.Message, tc.wantSub) {
					return
				}
			}
			t.Fatalf("expected diagnostic containing %q, got %v", tc.wantSub, diags)
		})
	}
}

func TestCheckAll_TypeAndEnumCalls(t *testing.T) {
	ifaces := &schema.Interfaces{
		Types: map[string]*schema.TypeDef{
			"User": {
				Fields: map[string]string{"name": "str"},
			},
		},
		WPOTypes: map[string]*schema.TypeDef{
			"UserView": {
				Fields: map[string]string{"name": "str"},
			},
		},
		Enums: map[string]*schema.EnumDef{
			"Role": {
				Members: map[string]any{"Admin": 1},
			},
		},
	}

	tests := []struct {
		name    string
		code    string
		wantSub string // empty means expect no diagnostics
	}{
		{
			name:    "type default constructor",
			code:    `u = User(); u.name;`,
			wantSub: "",
		},
		{
			name:    "type cast from int",
			code:    `u = User(42); u.name;`,
			wantSub: "",
		},
		{
			name:    "type cast from thing",
			code:    `u = User({name: "Alice"}); u.name;`,
			wantSub: "",
		},
		{
			name:    "type return inference catches unknown property",
			code:    `u = User(); u.missing;`,
			wantSub: "unknown property 'missing' on type 'User'",
		},
		{
			name:    "type cast rejects invalid arg type",
			code:    `User("bad");`,
			wantSub: "'User' argument 1 (value): expected (thing | int), got str",
		},
		{
			name:    "enum default constructor",
			code:    `Role();`,
			wantSub: "",
		},
		{
			name:    "enum cast from str",
			code:    `Role("admin");`,
			wantSub: "",
		},
		{
			name:    "enum rejects too many args",
			code:    `Role(1, 2);`,
			wantSub: "'Role' expects 0 to 1 argument(s), got 2",
		},
		{
			name:    "wrap-only type cannot be called",
			code:    `UserView();`,
			wantSub: "unknown function 'UserView'",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
			if tc.wantSub == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %v", diags)
				}
				return
			}
			for _, d := range diags {
				if strings.Contains(d.Message, tc.wantSub) {
					return
				}
			}
			t.Fatalf("expected diagnostic containing %q, got %v", tc.wantSub, diags)
		})
	}
}

func TestCheckAll_SelfReturnType(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"typed": {
					Methods: map[string]*schema.Callable{
						"assign": {
							WSE:     true,
							Returns: "self",
							Params: []schema.Param{
								{Name: "source", Type: "(thing | typed)"},
							},
						},
					},
				},
			},
		},
		Types: map[string]*schema.TypeDef{
			"User": {
				Fields: map[string]string{
					"name": "str",
				},
				Methods: map[string]*schema.Callable{
					"touch": {
						Returns: "self",
						Params: []schema.Param{
							{Name: "this", Type: "User"},
						},
					},
					"maybe_self": {
						Returns: "(self | nil)",
						Params: []schema.Param{
							{Name: "this", Type: "User"},
						},
					},
				},
			},
		},
	}

	tests := []struct {
		name    string
		src     schema.Source
		wantSub string // empty means expect no diagnostics
	}{
		{
			name:    "assign returns self for chained valid property",
			src:     schema.Source{Name: "test.ti", Code: `u = User{name: "Alice"}; u.assign({name: "Bob"}).name;`},
			wantSub: "",
		},
		{
			name:    "assign returns self and catches unknown chained property",
			src:     schema.Source{Name: "test.ti", Code: `u = User{name: "Alice"}; u.assign({name: "Bob"}).missing;`},
			wantSub: "unknown property 'missing' on type 'User'",
		},
		{
			name:    "method body returning this matches self return type",
			src:     schema.Source{Name: "type:User.touch", Code: `return this;`},
			wantSub: "",
		},
		{
			name:    "method body returning wrong type fails self return check",
			src:     schema.Source{Name: "type:User.touch", Code: `return "oops";`},
			wantSub: "closure return type mismatch: expected User, got str",
		},
		{
			name:    "method body returning nil matches (self | nil)",
			src:     schema.Source{Name: "type:User.maybe_self", Code: `return nil;`},
			wantSub: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{tc.src})
			if tc.wantSub == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %v", diags)
				}
				return
			}
			for _, d := range diags {
				if strings.Contains(d.Message, tc.wantSub) {
					return
				}
			}
			t.Fatalf("expected diagnostic containing %q, got %v", tc.wantSub, diags)
		})
	}
}

func TestCheckAll_EnumBuiltinsShadowCustomMethods(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"enum": {
					Methods: map[string]*schema.Callable{
						"value": {
							Returns: "any",
							Params:  nil,
						},
						"name": {
							Returns: "str",
							Params:  nil,
						},
					},
				},
			},
		},
		Enums: map[string]*schema.EnumDef{
			"Role": {
				Members: map[string]any{
					"Admin": 1,
					"Guest": 2,
				},
				Methods: map[string]*schema.Callable{
					// Shadowed by built-in enum.value() (expects 0 args, not 1)
					"value": {
						Returns: "str",
						Params: []schema.Param{
							{Name: "this", Type: "Role"},
							{Name: "extra", Type: "int"},
						},
					},
					// Not shadowed — custom method should still work
					"label": {
						Returns: "str",
						Params: []schema.Param{
							{Name: "this", Type: "Role"},
							{Name: "prefix", Type: "str"},
						},
					},
				},
			},
		},
	}

	tests := []struct {
		name    string
		code    string
		wantSub string // empty means expect no diagnostics
	}{
		{
			name:    "built-in enum.value() resolves on Role()",
			code:    `Role().value();`,
			wantSub: "",
		},
		{
			name:    "built-in enum.name() resolves on Role{Admin}",
			code:    `Role{Admin}.name();`,
			wantSub: "",
		},
		{
			name:    "custom value signature is shadowed by enum.value()",
			code:    `Role().value(1);`,
			wantSub: "'value' expects 0 argument(s), got 1",
		},
		{
			name:    "non-shadowed custom enum method still works",
			code:    `Role().label("Role: ");`,
			wantSub: "",
		},
		{
			name:    "unknown method on enum is rejected",
			code:    `Role().nope();`,
			wantSub: "unknown method 'nope' on type 'Role'",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
			if tc.wantSub == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %v", diags)
				}
				return
			}
			for _, d := range diags {
				if strings.Contains(d.Message, tc.wantSub) {
					return
				}
			}
			t.Fatalf("expected diagnostic containing %q, got %v", tc.wantSub, diags)
		})
	}
}

func TestCheckAll_ClosureVariables(t *testing.T) {
	ifaces := &schema.Interfaces{}

	tests := []struct {
		name    string
		src     schema.Source
		wantSub string // empty means expect no diagnostics
	}{
		{
			name:    "local typed closure variable called with valid arg",
			src:     schema.Source{Name: "test.ti", Code: "greet = |name: str| -> (str) `Hello {name}`; greet(\"Iris\");"},
			wantSub: "",
		},
		{
			name:    "local typed closure variable rejects wrong arg type",
			src:     schema.Source{Name: "test.ti", Code: "greet = |name: str| -> (str) `Hello {name}`; greet(1);"},
			wantSub: "'greet' argument 1 (arg1): expected str, got int",
		},
		{
			name:    "local typed closure variable rejects missing arg",
			src:     schema.Source{Name: "test.ti", Code: "greet = |name: str| -> (str) `Hello {name}`; greet();"},
			wantSub: "'greet' expects 1 argument(s), got 0",
		},
		{
			name:    "local typed closure variable rejects extra arg",
			src:     schema.Source{Name: "test.ti", Code: "greet = |name: str| -> (str) `Hello {name}`; greet(\"Iris\", \"Bob\");"},
			wantSub: "'greet' expects 1 argument(s), got 2",
		},
		{
			name:    "local zero-arg closure variable is callable",
			src:     schema.Source{Name: "test.ti", Code: "ping = || 1; ping();"},
			wantSub: "",
		},
		{
			name:    "local zero-arg closure variable rejects unexpected arg",
			src:     schema.Source{Name: "test.ti", Code: "ping = || 1; ping(42);"},
			wantSub: "'ping' expects 0 argument(s), got 1",
		},
		{
			name:    "local multi-param closure checks second arg type",
			src:     schema.Source{Name: "test.ti", Code: "add = |a: int, b: int| a + b; add(1, \"two\");"},
			wantSub: "'add' argument 2 (arg2): expected int, got str",
		},
		{
			name:    "closure-typed parameter accepts any args",
			src:     schema.Source{Name: "test.ti", Code: "|cb: closure| { cb(); cb(1, \"two\", true); };"},
			wantSub: "",
		},
		{
			name:    "unknown function is still rejected",
			src:     schema.Source{Name: "test.ti", Code: `nope("Iris");`},
			wantSub: "unknown function 'nope'",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{tc.src})
			if tc.wantSub == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %v", diags)
				}
				return
			}
			for _, d := range diags {
				if strings.Contains(d.Message, tc.wantSub) {
					return
				}
			}
			t.Fatalf("expected diagnostic containing %q, got %v", tc.wantSub, diags)
		})
	}
}

func TestCheckAll_ListFindPreservesElementType(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"list": {
					Methods: map[string]*schema.Callable{
						"find": {
							Returns: "any",
							Params: []schema.Param{
								{Name: "callback", Type: "closure"},
								{Name: "alt", Type: "any", Optional: true},
							},
						},
					},
				},
			},
		},
		Types: map[string]*schema.TypeDef{
			"User": {
				Fields: map[string]string{
					"name": "str",
				},
			},
		},
		Root: &schema.Root{
			Kind: "thing",
			Keys: map[string]string{
				"users": "list<User>",
			},
		},
	}

	tests := []struct {
		name    string
		code    string
		wantSub string // empty means expect no diagnostics
	}{
		{
			name:    "valid property on list.find result",
			code:    `.users.find(|x, y| x).name;`,
			wantSub: "",
		},
		{
			name:    "unknown property on list.find result is rejected",
			code:    `.users.find(|x, y| x).x;`,
			wantSub: "unknown property 'x' on type '(User | nil)'",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
			if tc.wantSub == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %v", diags)
				}
				return
			}
			for _, d := range diags {
				if strings.Contains(d.Message, tc.wantSub) {
					return
				}
			}
			t.Fatalf("expected diagnostic containing %q, got %v", tc.wantSub, diags)
		})
	}
}

func TestCheckAll_Modules(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"future": {
					Methods: map[string]*schema.Callable{
						"then": {
							Returns: "self",
							Params: []schema.Param{
								{Name: "callback", Type: "closure"},
							},
						},
						"else": {
							Returns: "self",
							Params: []schema.Param{
								{Name: "callback", Type: "closure"},
							},
						},
					},
				},
			},
		},
		Modules: map[string]*schema.ModuleDef{
			"mysqlendpoint": {
				Kind: "module",
				Name: "mysqlendpoint",
				Methods: map[string]*schema.Callable{
					"info": {
						Returns: "future<any>",
						Params: []schema.Param{
							{Name: "encryption_key", Type: "any"},
						},
					},
					"reload": {
						Returns: "future<any>",
						Params:  []schema.Param{},
					},
				},
			},
		},
	}

	tests := []struct {
		name    string
		code    string
		wantSub string // empty means expect no diagnostics
	}{
		{
			name:    "valid module call with arg and chained then/else",
			code:    `mysqlendpoint.info("secret").then(|res| res).else(|err| err);`,
			wantSub: "",
		},
		{
			name:    "valid zero-arg module call",
			code:    `mysqlendpoint.reload();`,
			wantSub: "",
		},
		{
			name:    "missing required module arg",
			code:    `mysqlendpoint.info();`,
			wantSub: "expects 1 argument(s), got 0",
		},
		{
			name:    "unexpected arg on zero-arg module method",
			code:    `mysqlendpoint.reload(1);`,
			wantSub: "expects 0 argument(s), got 1",
		},
		{
			name:    "unknown module method",
			code:    `mysqlendpoint.nope();`,
			wantSub: "unknown method 'nope'",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
			if tc.wantSub == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %v", diags)
				}
				return
			}
			for _, d := range diags {
				if strings.Contains(d.Message, tc.wantSub) {
					return
				}
			}
			t.Fatalf("expected diagnostic containing %q, got %v", tc.wantSub, diags)
		})
	}
}

func TestCheckAll_Tasks(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"task": {
					Methods: map[string]*schema.Callable{
						"again_in": {
							Returns: "nil",
							Params: []schema.Param{
								{Name: "unit", Type: "str"},
								{Name: "amount", Type: "int"},
							},
						},
					},
				},
			},
		},
		Types: map[string]*schema.TypeDef{
			"User": {
				Fields: map[string]string{
					"name": "str",
				},
			},
		},
	}

	tests := []struct {
		name     string
		src      schema.Source
		wantCode string
		wantMsg  string
	}{
		{
			name: "valid task with typed arg",
			src: schema.Source{
				Name: "task:4",
				Code: `|task,user|{task.again_in('minutes',5);user.name;}`,
				Args: []string{"User"},
			},
		},
		{
			name: "unknown property on task arg",
			src: schema.Source{
				Name: "task:5",
				Code: `|task,user|{task.again_in('minutes',5);user.namee;}`,
				Args: []string{"User"},
			},
			wantCode: CodeUnknownProperty,
			wantMsg:  "unknown property 'namee' on type 'User'",
		},
		{
			name: "zero-arg task closure",
			src: schema.Source{
				Name: "task:6",
				Code: `||6/0`,
			},
		},
		{
			name: "unknown method on task",
			src: schema.Source{
				Name: "task:7",
				Code: `|task|{task.nope();}`,
			},
			wantCode: CodeUnknownMethod,
			wantMsg:  "unknown method 'nope' on type 'task'",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{tc.src})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_LiveMethodClosureReturn(t *testing.T) {
	ifaces := &schema.Interfaces{
		Types: map[string]*schema.TypeDef{
			"User": {
				Fields: map[string]string{
					"name": "str",
				},
			},
			"Root": {
				Fields: map[string]string{
					"users": "list<User>",
				},
				Methods: map[string]*schema.Callable{
					"add_user": {
						Returns: "User",
						Params: []schema.Param{
							{Name: "this", Type: "Root"},
							{Name: "name", Type: "str"},
						},
					},
				},
			},
		},
	}

	tests := []struct {
		name     string
		src      schema.Source
		wantCode string
		wantMsg  string
	}{
		{
			name: "valid live method closure returning declared type",
			src: schema.Source{
				Name: "type:Root.add_user",
				Code: `|this, name: str| -> (User) { User{name: name}; }`,
			},
		},
		{
			name: "live method closure with wrong body return type",
			src: schema.Source{
				Name: "type:Root.add_user",
				Code: `|this, name: str| -> (User) { 123; }`,
			},
			wantCode: CodeReturnTypeMismatch,
			wantMsg:  "expected (User), got int",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{tc.src})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_UnionMethodLookup(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"str": {
					Methods: map[string]*schema.Callable{
						"len": {Returns: "int"},
					},
				},
			},
		},
		Enums: map[string]*schema.EnumDef{
			"Role": {
				Methods: map[string]*schema.Callable{
					"len": {
						Returns: "int",
						Params: []schema.Param{
							{Name: "this", Type: "(int | float | str | bytes | thing | typed)"},
						},
					},
				},
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "known method on one union member",
			code: `|this| -> (int) { this.len(); }`,
		},
		{
			name:     "unknown method on all union members",
			code:     `|this| -> (int) { this.nope(); }`,
			wantCode: CodeUnknownMethod,
			wantMsg:  "unknown method 'nope' on type '(int | float | str | bytes | thing | typed)'",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "enum:Role.len", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_InlineThingProps(t *testing.T) {

	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"datetime": {
					Methods: map[string]*schema.Callable{
						"extract": {
							Returns: "(int | {day: int, gmt_offset: int, hour: int, minute: int, month: int, second: int, year: int})",
							Params: []schema.Param{
								{Name: "key", Type: "str", Optional: true},
							},
						},
					},
				},
			},
		},
		Root: &schema.Root{
			Kind: "type",
			Name: "Root",
		},
		Types: map[string]*schema.TypeDef{
			"Root": {
				Fields: map[string]string{
					"dt": "datetime",
				},
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "valid property on inline thing union return",
			code: `x = .dt.extract(); x.year;`,
		},
		{
			name: "valid chained property access",
			code: `.dt.extract().month;`,
		},
		{
			name:     "unknown property on inline thing union return",
			code:     `x = .dt.extract(); x.f;`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "unknown property 'f' on type '(int | {day: int, gmt_offset: int, hour: int, minute: int, month: int, second: int, year: int})'",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "test.ti", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_TupleIndexing(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"str": {
					Methods: map[string]*schema.Callable{
						"upper": {Returns: "str"},
					},
				},
				"int": {
					Methods: map[string]*schema.Callable{
						"is_even": {Returns: "bool"},
					},
				},
			},
		},
		Root: &schema.Root{
			Kind: "type",
			Name: "Root",
		},
		Types: map[string]*schema.TypeDef{
			"Root": {
				Methods: map[string]*schema.Callable{
					"get_name_len": {
						Returns: "([str, int])",
						Params: []schema.Param{
							{Name: "this", Type: "Root"},
							{Name: "name", Type: "str"},
						},
					},
				},
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "valid method on tuple element 0 (str)",
			code: `ret = .get_name_len("Iris"); ret[0].upper();`,
		},
		{
			name: "valid method on tuple element 1 (int)",
			code: `ret = .get_name_len("Iris"); ret[1].is_even();`,
		},
		{
			name:     "unknown method on tuple element 0",
			code:     `ret = .get_name_len("Iris"); ret[0].is_even();`,
			wantCode: CodeUnknownMethod,
			wantMsg:  "unknown method 'is_even' on type 'str'",
		},
		{
			name: "chained indexing directly on call return",
			code: `.get_name_len("Iris")[0].upper();`,
		},
		{
			name: "assignment to tuple element",
			code: `ret = .get_name_len("Iris"); ret[0] = "New";`,
		},
		{
			name: "non-literal index falls back without false error",
			code: `ret = .get_name_len("Iris"); i = 0; ret[i].upper();`,
		},
		{
			name: "expression index falls back without false error",
			code: `ret = .get_name_len("Iris"); ret[0 + 1].is_even();`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "test.ti", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_ForLoopTypes(t *testing.T) {
	ifaces := &schema.Interfaces{}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsgs []string
	}{
		{
			name: "invalid binops on list<str> element and int index",
			code: `
for (s, n in ['a', 'b', 'c']) {
    n + 'a';
    s + 2;
};`,
			wantCode: CodeInvalidBinOp,
			wantMsgs: []string{
				"`+` not supported between `int` and `str`",
				"`+` not supported between `str` and `int`",
			},
		},
		{
			name: "valid ops on list<str> element and int index",
			code: `
for (s, n in ['a', 'b', 'c']) {
    s + '!';
    n + 1;
};`,
		},
		{
			name: "empty or mixed list falls back cleanly",
			code: `
for (x, n in ['a', 1]) {
    x + '!';
    n + 1;
};`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "test.ti", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %v", diags)
				}
				return
			}
			for _, msg := range tc.wantMsgs {
				found := false
				for _, d := range diags {
					if d.Code == tc.wantCode && strings.Contains(d.Message, msg) {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("expected %s containing %q, got %v", tc.wantCode, msg, diags)
				}
			}
		})
	}
}

func TestCheckAll_DictGenericReturn(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Functions: map[string]*schema.Callable{
				"uuid": {
					Name:    "uuid",
					Params:  []schema.Param{{Name: "inp", Type: "str"}},
					Returns: "uuid",
					WSE:     false,
				},
			},
			Types: map[string]*schema.BuiltinType{
				"dict": {
					Methods: map[string]*schema.Callable{
						"del": {
							Returns: "V",
							Params: []schema.Param{
								{Name: "key", Type: "K"},
							},
						},
						"get": {
							Returns: "V",
							Params: []schema.Param{
								{Name: "key", Type: "K"},
								{Name: "alt", Type: "any", Optional: true},
							},
						},
					},
				},
			},
		},
		Root: &schema.Root{
			Kind: "type",
			Name: "Root",
		},
		Types: map[string]*schema.TypeDef{
			"Root": {
				Fields: map[string]string{
					"lookup": "dict<uuid:str>",
				},
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name:     "dict.del returns value type str, adding int errors",
			code:     `x = .lookup.del(uuid(u)); x + 4;`,
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `str` and `int`",
		},
		{
			name: "dict.del returns value type str, concatenating str is valid",
			code: `x = .lookup.del(uuid(u)); x + "!";`,
		},
		{
			name:     "dict.get returns value type str, adding int errors",
			code:     `x = .lookup.get(uuid(u)); x + 4;`,
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `(str | nil)` and `int`",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "test.ti", Code: tc.code, Vars: map[string]any{"u": "as_uuid"}},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_UnknownVar(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Functions: map[string]*schema.Callable{
				"new_procedure": {
					Returns: "str",
					Params: []schema.Param{
						{Name: "name", Type: "str"},
						{Name: "closure", Type: "closure"},
					},
				},
			},
			Types: map[string]*schema.BuiltinType{
				"list": {
					Methods: map[string]*schema.Callable{
						"map": {Returns: "list"},
					},
				},
			},
		},
		Modules: map[string]*schema.ModuleDef{
			"mysqlendpoint": {
				Methods: map[string]*schema.Callable{
					"info": {
						Returns: "future",
						Params:  []schema.Param{{Name: "key", Type: "str"}},
					},
				},
			},
		},
	}

	tests := []struct {
		name    string
		code    string
		vars    map[string]any
		wantVar string // empty means expect no unknown-var diagnostics
	}{
		// ... (all other cases unchanged)
		{
			name: "variable injected via Source.Vars",
			code: "limit + 1;",
			vars: map[string]any{
				"limit": 0,
			},
		},
		{
			name:    "unknown variable even when Source.Vars has other keys",
			code:    "limit + missing;",
			vars:    map[string]any{"limit": 0},
			wantVar: "missing",
		},
		{
			name: "module name is not reported as unknown-var",
			code: "mysqlendpoint.info('k');",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{
					Name: "test.ti",
					Code: tc.code,
					Vars: tc.vars,
				},
			})

			if tc.wantVar == "" {
				for _, d := range diags {
					if d.Code == CodeUnknownVar {
						t.Fatalf("unexpected unknown-var diagnostic: %v", d)
					}
				}
				return
			}

			wantMsg := fmt.Sprintf("variable `%s` is undefined", tc.wantVar)
			for _, d := range diags {
				if d.Code == CodeUnknownVar && strings.Contains(d.Message, wantMsg) {
					return
				}
			}
			t.Fatalf("expected unknown-var diagnostic containing %q, got %v", wantMsg, diags)
		})
	}
}

func TestCheckAll_DictVmap(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Functions: map[string]*schema.Callable{
				"uuid": {
					Name:    "uuid",
					Params:  []schema.Param{{Name: "inp", Type: "str"}},
					Returns: "uuid",
					WSE:     false,
				},
			},
			Types: map[string]*schema.BuiltinType{
				"dict": {
					Methods: map[string]*schema.Callable{
						"vmap": {
							Returns: "dict",
							Params: []schema.Param{
								{Name: "callback", Type: "closure"},
							},
						},
						"get": {
							Returns: "V",
							Params: []schema.Param{
								{Name: "key", Type: "K"},
								{Name: "alt", Type: "any", Optional: true},
							},
						},
					},
				},
				"str": {
					Methods: map[string]*schema.Callable{
						"upper": {Returns: "str"},
					},
				},
			},
		},
		Root: &schema.Root{
			Kind: "type",
			Name: "Root",
		},
		Types: map[string]*schema.TypeDef{
			"Root": {
				Fields: map[string]string{
					"d": "dict<uuid:str>",
				},
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		vars     map[string]any
		wantCode string
		wantMsg  string
	}{
		{
			name: "vmap closure receives V (str) and returns dict<K:str> from hint",
			code: `r = .d.vmap(|v| -> (str) v.upper()); r.get(uuid(u)) + "!";`,
			vars: map[string]any{"u": "as_uuid"},
		},
		{
			name:     "vmap with str return hint yields dict<uuid:str>, adding int to value errors",
			code:     `r = .d.vmap(|v| -> (str) v.upper()); r.get(uuid(u)) + 4;`,
			vars:     map[string]any{"u": "as_uuid"},
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `(str | nil)` and `int`",
		},
		{
			name: "vmap without return hint yields dict<uuid:any>",
			code: `r = .d.vmap(|v| 123); r.get(uuid(u)) + 4;`,
			vars: map[string]any{"u": "as_uuid"},
		},
		{
			name:     "vmap passes V (str) to callback, invalid op on v errors",
			code:     `.d.vmap(|v| v + 4);`,
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `str` and `int`",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{
					Name: "test.ti",
					Code: tc.code,
					Vars: tc.vars,
				},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_DictAndListMethods(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Functions: map[string]*schema.Callable{
				"uuid": {
					Name:    "uuid",
					Params:  []schema.Param{{Name: "inp", Type: "str"}},
					Returns: "uuid",
				},
			},
			Types: map[string]*schema.BuiltinType{
				"dict": {
					Methods: map[string]*schema.Callable{
						"copy":        {Returns: "dict<K:V>", Params: []schema.Param{{Name: "deep", Type: "int", Optional: true}}},
						"dup":         {Returns: "dict<K:V>", Params: []schema.Param{{Name: "deep", Type: "int", Optional: true}}},
						"filter":      {Returns: "dict<K:V>", Params: []schema.Param{{Name: "callback", Type: "closure"}}},
						"keys":        {Returns: "list<K>"},
						"values":      {Returns: "list<V>"},
						"restriction": {Returns: "[str, str]"},
						"has":         {Returns: "bool", Params: []schema.Param{{Name: "key", Type: "K"}}},
						"set":         {Returns: "V", Params: []schema.Param{{Name: "key", Type: "K"}, {Name: "value", Type: "V"}}, WSE: true},
						"del":         {Returns: "V", Params: []schema.Param{{Name: "key", Type: "K"}}, WSE: true},
						"vmap":        {Returns: "dict<K:any>", Params: []schema.Param{{Name: "callback", Type: "closure"}}},
					},
				},
				"list": {
					Methods: map[string]*schema.Callable{
						"choice": {Returns: "T"},
						"copy":   {Returns: "list<T>", Params: []schema.Param{{Name: "deep", Type: "int", Optional: true}}},
						"dup":    {Returns: "list<T>", Params: []schema.Param{{Name: "deep", Type: "int", Optional: true}}},
						"every":  {Returns: "bool", Params: []schema.Param{{Name: "callback", Type: "closure"}}},
						"extend": {Returns: "int", Params: []schema.Param{{Name: "source", Type: "(list<T> | tuple<T>)"}}, WSE: true},
						"map_id": {Returns: "list<int>"},
						"push":   {Returns: "int", Params: []schema.Param{{Name: "item", Type: "any", Variadic: true}}, WSE: true},
					},
				},
			},
		},
		Root: &schema.Root{Kind: "type", Name: "Root"},
		Types: map[string]*schema.TypeDef{
			"Root": {
				Fields: map[string]string{
					"lookup":  "dict<uuid:str>",
					"numbers": "list<int>",
				},
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		// --- dict ---
		{
			name: "dict.copy preserves dict<K:V>",
			code: `c = .lookup.copy(); c.values()[0] + "!";`,
		},
		{
			name:     "dict.copy preserves dict<K:V> and catches invalid binop on value",
			code:     `c = .lookup.copy(); c.values()[0] + 4;`,
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `str` and `int`",
		},
		{
			name: "dict.filter preserves dict<K:V>",
			code: `f = .lookup.filter(|k, v| v == "a"); f.set(uuid(u), "b");`,
		},
		{
			name: "dict.restriction returns [str, str]",
			code: `r = .lookup.restriction(); r[0] + r[1];`,
		},
		{
			name:     "dict.restriction element 0 is str, adding int errors",
			code:     `r = .lookup.restriction(); r[0] + 1;`,
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `str` and `int`",
		},
		{
			name:     "dict.values returns list<V>, adding int to element errors",
			code:     `vs = .lookup.values(); vs[0] + 1;`,
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `str` and `int`",
		},

		// --- list ---
		{
			name: "list.choice returns T (int)",
			code: `.numbers.choice() + 1;`,
		},
		{
			name:     "list.choice returns T (int), adding str errors",
			code:     `.numbers.choice() + "x";`,
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `int` and `str`",
		},
		{
			name: "list.copy preserves list<T>",
			code: `c = .numbers.copy(); c[0] + 1;`,
		},
		{
			name:     "list.copy preserves list<T> and catches invalid binop",
			code:     `c = .numbers.copy(); c[0] + "x";`,
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `int` and `str`",
		},
		{
			name: "list.extend accepts list<int>",
			code: `.numbers.extend([5, 6, 8]);`,
		},
		{
			name: "list.map_id returns list<int>",
			code: `ids = .numbers.map_id(); ids[0] + 1;`,
		},
		{
			name:     "list.every returns bool, adding int errors",
			code:     `.numbers.every(|n| n > 0) + 1;`,
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `bool` and `int`",
		},
		{
			name: "list.extend accepts list<int>",
			code: `.numbers.extend([5, 6, 8]);`,
		},
		{
			name: "list.extend accepts empty list",
			code: `.numbers.extend([]);`,
		},
		{
			name:     "list.extend rejects mixed list<(int | str)> on list<int>",
			code:     `.numbers.extend([5, 6, 'c']);`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "expected (list<int> | tuple<int>), got list<(int | str)>",
		},
		{
			name:     "list.extend rejects list<str> on list<int>",
			code:     `.numbers.extend(['a', 'b']);`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "expected (list<int> | tuple<int>), got list<str>",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "test.ti", Code: tc.code, Vars: map[string]any{"u": "as_uuid"}},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_OfTypeAndMapType(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"int": {
					Methods: map[string]*schema.Callable{
						"of_type": {
							Returns: "typed",
							Params:  []schema.Param{{Name: "type", Type: "str"}},
						},
					},
				},
				"list": {
					Methods: map[string]*schema.Callable{
						"map_type": {
							Returns: "list<typed>",
							Params:  []schema.Param{{Name: "type", Type: "str"}},
						},
					},
				},
			},
		},
		Types: map[string]*schema.TypeDef{
			"User": {
				Fields: map[string]string{
					"name": "str",
					"age":  "int",
				},
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		vars     map[string]any
		wantCode string
		wantMsg  string
	}{
		{
			name: "int.of_type allows valid field on narrowed type",
			code: `u = (5).of_type('User'); u.name + '!';`,
		},
		{
			name:     "int.of_type catches unknown field on narrowed type",
			code:     `u = (5).of_type('User'); u.namee;`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "namee",
		},
		{
			name:     "int.of_type catches invalid binop on narrowed field",
			code:     `u = (5).of_type('User'); u.name + 1;`,
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `str` and `int`",
		},
		{
			name: "int.of_type with dynamic variable falls back cleanly",
			code: `u = (5).of_type(t); u.anything;`,
			vars: map[string]any{"t": "str"},
		},
		{
			name: "list.map_type narrows to list<User> for indexing and loops",
			code: `
users = [1, 2].map_type('User');
users[0].name + '!';
for (u in users) {
    u.age + 1;
};`,
		},
		{
			name:     "list.map_type catches unknown field on element",
			code:     `users = [1, 2].map_type('User'); users[0].namee;`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "namee",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "test.ti", Code: tc.code, Vars: tc.vars},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_ListReduceParamInference(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"list": {
					Methods: map[string]*schema.Callable{
						"reduce": {
							Returns: "any",
							Params: []schema.Param{
								{Name: "cb", Type: "closure"},
								{Name: "init", Type: "any", Optional: true},
							},
						},
						"push": {
							Returns: "self",
							Params:  []schema.Param{{Name: "item", Type: "any"}},
							WSE:     true,
						},
					},
				},
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "valid reduce with accumulator first and element second",
			code: `
x = [7, 8, 9].reduce(|o, i| {
	o.push(i);
	o;
}, []);`,
		},
		{
			name: "swapped reduce params catches calling list method on int element",
			code: `
x = [7, 8, 9].reduce(|o, i| {
	i.push(o);
	i;
}, []);`,
			wantCode: CodeUnknownMethod,
			wantMsg:  "unknown method 'push' on type 'int'",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "test.ti", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_TypeGuardNarrowing(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Functions: map[string]*schema.Callable{
				"is_nil": {
					Returns: "bool",
					Params:  []schema.Param{{Name: "value", Type: "any"}},
				},
				"is_err": {
					Returns: "bool",
					Params:  []schema.Param{{Name: "value", Type: "any"}},
				},
			},
		},
		Root: &schema.Root{
			Kind: "type",
			Name: "Root",
		},
		Types: map[string]*schema.TypeDef{
			"Root": {
				Fields: map[string]string{
					"user_or_nil": "(User | nil)",
					"user_or_err": "(User | error)",
				},
			},
			"User": {
				Fields: map[string]string{
					"name": "str",
					"age":  "int",
				},
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "if (!is_nil(x)) narrows (User | nil) to User",
			code: `|| {
				u = .user_or_nil;
				if (!is_nil(u)) {
					u.name + '!';
				};
			}`,
		},
		{
			name: "if (!is_nil(x)) still catches typo on narrowed User",
			code: `|| {
				u = .user_or_nil;
				if (!is_nil(u)) {
					u.nmae;
				};
			}`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "unknown property 'nmae' on type 'User'",
		},
		{
			name: "if (is_nil(x)) else narrows else branch to User",
			code: `|| {
				u = .user_or_nil;
				if (is_nil(u)) {
					'missing';
				} else {
					u.age + 1;
				};
			}`,
		},
		{
			name: "if (is_nil(x)) else catches invalid binop on narrowed field",
			code: `|| {
				u = .user_or_nil;
				if (is_nil(u)) {
					'missing';
				} else {
					u.name + 1;
				};
			}`,
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `str` and `int`",
		},
		{
			name: "if (!is_err(x)) narrows (User | error) to User",
			code: `|| {
				u = .user_or_err;
				if (!is_err(u)) {
					u.name + '!';
				};
			}`,
		},
		{
			name: "if (!is_err(x)) catches unknown property on narrowed User",
			code: `|| {
				u = .user_or_err;
				if (!is_err(u)) {
					u.nmae;
				};
			}`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "unknown property 'nmae' on type 'User'",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "type:Root.test", Code: tc.code},
			})

			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_TypeGuardNarrowing_AllGuards(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Functions: map[string]*schema.Callable{
				"is_array": {Returns: "bool", Params: []schema.Param{{Name: "value", Type: "any"}}},
				"is_raw":   {Returns: "bool", Params: []schema.Param{{Name: "value", Type: "any"}}},
				"is_email": {Returns: "bool", Params: []schema.Param{{Name: "value", Type: "any"}}},
				"is_nan":   {Returns: "bool", Params: []schema.Param{{Name: "value", Type: "any"}}},
				"is_nil":   {Returns: "bool", Params: []schema.Param{{Name: "value", Type: "any"}}},
			},
		},
		Root: &schema.Root{
			Kind: "type",
			Name: "Root",
		},
		Types: map[string]*schema.TypeDef{
			"Root": {
				Fields: map[string]string{
					"str_or_nil":   "(str | nil)",
					"float_or_nil": "(float | nil)",
					"arr_or_nil":   "(list | tuple | nil)",
					"raw_or_int":   "(str | bytes | mpdata | int)",
				},
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "is_email narrows positive branch to str",
			code: `|| {
				x = .str_or_nil;
				if (is_email(x)) {
					x + '!';
				};
			}`,
		},
		{
			name: "!is_email does NOT strip str from (str | nil)",
			code: `|| {
				x = .str_or_nil;
				if (!is_email(x)) {
					x + 1;
				};
			}`,
			// If str were stripped, x would be nil and we'd get invalid-binop on nil + int.
			// Keeping (str | nil) should still flag str/nil incompatibility or stay unnarrowed.
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `(str | nil)` and `int`",
		},
		{
			name: "is_email else branch does NOT strip str from (str | nil)",
			code: `|| {
				x = .str_or_nil;
				if (is_email(x)) {
					'ok';
				} else {
					x + 1;
				};
			}`,
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `(str | nil)` and `int`",
		},
		{
			name: "!is_nan does NOT strip float from (float | nil)",
			code: `|| {
				x = .float_or_nil;
				if (!is_nan(x)) {
					x + '!';
				};
			}`,
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `(float | nil)` and `str`",
		},
		{
			name: "!is_array strips list and tuple leaving nil",
			code: `|| {
				x = .arr_or_nil;
				if (!is_array(x)) {
					x + 1;
				};
			}`,
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `nil` and `int`",
		},
		{
			name: "!is_raw strips str, bytes, mpdata leaving int",
			code: `|| {
				x = .raw_or_int;
				if (!is_raw(x)) {
					x + 1;
				};
			}`,
		},
		{
			name: "is_raw positive branch catches int-only binop",
			code: `|| {
				x = .raw_or_int;
				if (is_raw(x)) {
					x + 1;
				};
			}`,
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `(str | bytes | mpdata)` and `int`",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "type:Root.test", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_SortRules(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"list": {
					Methods: map[string]*schema.Callable{
						"sort": {
							Name:    "sort",
							Returns: "list",
							Params: []schema.Param{
								{Name: "callback_or_reverse", Type: "(closure | bool)", Optional: true},
								{Name: "reverse", Type: "bool", Optional: true},
							},
						},
					},
				},
				"tuple": {
					Methods: map[string]*schema.Callable{
						"sort": {
							Name:    "sort",
							Returns: "list",
							Params: []schema.Param{
								{Name: "callback_or_reverse", Type: "(closure | bool)", Optional: true},
								{Name: "reverse", Type: "bool", Optional: true},
							},
						},
					},
				},
			},
		},
		Root: &schema.Root{
			Kind: "type",
			Name: "Root",
		},
		Types: map[string]*schema.TypeDef{
			"Root": {
				Fields: map[string]string{
					"nums":  "list<int>",
					"pair":  "tuple<int>",
					"store": "Store",
				},
			},
			"Store": {
				Methods: map[string]*schema.Callable{
					"sort": {
						Name:    "sort",
						Returns: "list",
						Params: []schema.Param{
							{Name: "self", Type: "Store"},
							{Name: "desc", Type: "bool"},
							{Name: "stable", Type: "bool"},
						},
					},
				},
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "no arguments is valid",
			code: `|| { .nums.sort(); }`,
		},
		{
			name: "single bool reverse argument is valid",
			code: `|| { .nums.sort(true); }`,
		},
		{
			name: "1-arg closure with reverse is valid",
			code: `|| { .nums.sort(|x| x, true); }`,
		},
		{
			name: "2-arg comparator returning int is valid",
			code: `|| { .nums.sort(|a, b| a <=> b); }`,
		},
		{
			name: "2-arg comparator with explicit int return hint is valid",
			code: `|| { .nums.sort(|a, b| -> (int) { a <=> b }); }`,
		},
		{
			name:     "bool followed by second argument is rejected",
			code:     `|| { .nums.sort(true, false); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'sort' cannot take a second argument when the first argument is a bool",
		},
		{
			name:     "2-arg comparator with reverse is rejected on list",
			code:     `|| { .nums.sort(|a, b| a <=> b, true); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'sort' cannot use the 'reverse' argument with a 2-argument comparator closure",
		},
		{
			name:     "2-arg comparator with reverse is rejected on tuple",
			code:     `|| { .pair.sort(|a, b| a <=> b, true); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'sort' cannot use the 'reverse' argument with a 2-argument comparator closure",
		},
		{
			name:     "2-arg comparator returning bool is rejected",
			code:     `|| { .nums.sort(|a, b| a < b); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'sort' 2-argument comparator closure must return int, got bool",
		},
		{
			name: "custom type sort method is untouched",
			code: `|| { .store.sort(true, false); }`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "type:Root.test", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_RoomEmitRules(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"room": {
					Methods: map[string]*schema.Callable{
						"emit": {
							Name:    "emit",
							Returns: "nil",
							Params: []schema.Param{
								{Name: "event_or_deep", Type: "(str | int)"},
								{Name: "event_or_flags", Type: "(str | int)", Optional: true},
								{Name: "event_or_arg", Type: "(str | any)", Optional: true},
								{Name: "arg", Type: "any", Optional: true, Variadic: true},
							},
						},
					},
				},
			},
		},
		Root: &schema.Root{
			Kind: "type",
			Name: "Root",
		},
		Types: map[string]*schema.TypeDef{
			"Root": {
				Fields: map[string]string{
					"ch":     "room",
					"custom": "CustomRoom",
				},
			},
			"CustomRoom": {
				Methods: map[string]*schema.Callable{
					"emit": {
						Name:    "emit",
						Returns: "nil",
						Params: []schema.Param{
							{Name: "self", Type: "CustomRoom"},
							{Name: "code", Type: "int"},
						},
					},
				},
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "event only is valid",
			code: `|| { .ch.emit('my-event'); }`,
		},
		{
			name: "event with extra args is valid",
			code: `|| { .ch.emit('my-event', 1, 'ok', true); }`,
		},
		{
			name: "deep and event is valid",
			code: `|| { .ch.emit(2, 'my-event'); }`,
		},
		{
			name: "deep, event, and extra args is valid",
			code: `|| { .ch.emit(2, 'my-event', 42, 'data'); }`,
		},
		{
			name: "deep, flags, and event is valid",
			code: `|| { .ch.emit(2, 1, 'my-event'); }`,
		},
		{
			name: "deep, flags, event, and extra args is valid",
			code: `|| { .ch.emit(2, 1, 'my-event', 'payload'); }`,
		},
		{
			name:     "deep without event is rejected",
			code:     `|| { .ch.emit(2); }`,
			wantCode: CodeWrongArity,
			wantMsg:  "'emit' with a 'deep' argument requires an event name",
		},
		{
			name:     "deep and flags without event is rejected",
			code:     `|| { .ch.emit(2, 1); }`,
			wantCode: CodeWrongArity,
			wantMsg:  "'emit' with 'deep' and 'flags' arguments requires an event name",
		},
		{
			name:     "deep, flags, and non-str event is rejected",
			code:     `|| { .ch.emit(2, 1, 123); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'emit' argument 3 (event): expected str, got int",
		},
		{
			name:     "deep followed by bool is rejected",
			code:     `|| { .ch.emit(2, true); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'emit' argument 2 (event_or_flags): expected (str | int), got bool",
		},
		{
			name: "custom type emit method is untouched",
			code: `|| { .custom.emit(2); }`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "type:Root.test", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_StrReplaceRules(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"str": {
					Methods: map[string]*schema.Callable{
						"replace": {
							Name:    "replace",
							Returns: "str",
							Params: []schema.Param{
								{Name: "pattern", Type: "(str | regex)"},
								{Name: "replacement", Type: "(str | closure)"},
								{Name: "limit", Type: "int", Optional: true},
							},
						},
					},
				},
			},
		},
		Root: &schema.Root{
			Kind: "type",
			Name: "Root",
		},
		Types: map[string]*schema.TypeDef{
			"Root": {
				Fields: map[string]string{
					"s":      "str",
					"custom": "CustomStr",
				},
			},
			"CustomStr": {
				Methods: map[string]*schema.Callable{
					"replace": {
						Name:    "replace",
						Returns: "str",
						Params: []schema.Param{
							{Name: "self", Type: "CustomStr"},
							{Name: "pattern", Type: "str"},
							{Name: "fn", Type: "closure"},
						},
					},
				},
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "str pattern with str replacement is valid",
			code: `|| { .s.replace('blue', 'black'); }`,
		},
		{
			name: "str pattern with positive limit is valid",
			code: `|| { .s.replace('white', 'black', 1); }`,
		},
		{
			name: "str pattern with negative limit is valid",
			code: `|| { .s.replace('red', 'black', -1); }`,
		},
		{
			name: "closure returning str is valid",
			code: `|| { .s.replace('a', || 'b'); }`,
		},
		{
			name: "closure with explicit str return hint is valid",
			code: `|| { .s.replace('a', |start, end| -> (str) { 'b' }); }`,
		},
		{
			name:     "closure returning int is rejected",
			code:     `|| { .s.replace('a', || 123); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'replace' replacement closure must return str, got int",
		},
		{
			name:     "closure returning bool with params is rejected",
			code:     `|| { .s.replace('a', |start, end| true); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'replace' replacement closure must return str, got bool",
		},
		{
			name:     "closure with explicit non-str return hint is rejected",
			code:     `|| { .s.replace('a', || -> (int) { 42 }); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'replace' replacement closure must return str, got int",
		},
		{
			name: "custom type replace method is untouched",
			code: `|| { .custom.replace('a', || 123); }`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "type:Root.test", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_StrSplitRules(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"str": {
					Methods: map[string]*schema.Callable{
						"split": {
							Name:    "split",
							Returns: "list<str>",
							Params: []schema.Param{
								{Name: "separator_or_limit", Type: "(str | regex | int)", Optional: true},
								{Name: "limit", Type: "int", Optional: true},
							},
						},
					},
				},
			},
		},
		Root: &schema.Root{
			Kind: "type",
			Name: "Root",
		},
		Types: map[string]*schema.TypeDef{
			"Root": {
				Fields: map[string]string{
					"s":      "str",
					"custom": "CustomStr",
				},
			},
			"CustomStr": {
				Methods: map[string]*schema.Callable{
					"split": {
						Name:    "split",
						Returns: "list<str>",
						Params: []schema.Param{
							{Name: "self", Type: "CustomStr"},
							{Name: "start", Type: "int"},
							{Name: "end", Type: "int"},
						},
					},
				},
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "no arguments is valid",
			code: `|| { .s.split(); }`,
		},
		{
			name: "positive limit only is valid",
			code: `|| { .s.split(1); }`,
		},
		{
			name: "negative limit only is valid",
			code: `|| { .s.split(-1); }`,
		},
		{
			name: "str separator only is valid",
			code: `|| { .s.split(','); }`,
		},
		{
			name: "str separator with limit is valid",
			code: `|| { .s.split(',', 2); }`,
		},
		{
			name: "str separator with negative limit is valid",
			code: `|| { .s.split(',', -1); }`,
		},
		{
			name:     "int limit followed by second argument is rejected",
			code:     `|| { .s.split(1, 2); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'split' cannot take a second argument when the first argument is a limit (int)",
		},
		{
			name:     "negative int limit followed by second argument is rejected",
			code:     `|| { .s.split(-1, 2); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'split' cannot take a second argument when the first argument is a limit (int)",
		},
		{
			name: "custom type split method is untouched",
			code: `|| { .custom.split(1, 2); }`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "type:Root.test", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_TimeUnitRules(t *testing.T) {
	moveParams := []schema.Param{
		{Name: "unit", Type: "str"},
		{Name: "num", Type: "int"},
	}
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"datetime": {
					Methods: map[string]*schema.Callable{
						"move": {Name: "move", Returns: "datetime", Params: moveParams},
					},
				},
				"timeval": {
					Methods: map[string]*schema.Callable{
						"move": {Name: "move", Returns: "timeval", Params: moveParams},
					},
				},
				"task": {
					Methods: map[string]*schema.Callable{
						"again_in": {Name: "again_in", Returns: "nil", Params: moveParams},
					},
				},
			},
		},
		Root: &schema.Root{
			Kind: "type",
			Name: "Root",
		},
		Types: map[string]*schema.TypeDef{
			"Root": {
				Fields: map[string]string{
					"dt":     "datetime",
					"tv":     "timeval",
					"tk":     "task",
					"unit":   "str",
					"custom": "CustomMover",
				},
			},
			"CustomMover": {
				Methods: map[string]*schema.Callable{
					"move": {
						Name:    "move",
						Returns: "nil",
						Params: []schema.Param{
							{Name: "self", Type: "CustomMover"},
							{Name: "dir", Type: "str"},
							{Name: "n", Type: "int"},
						},
					},
					"again_in": {
						Name:    "again_in",
						Returns: "nil",
						Params: []schema.Param{
							{Name: "self", Type: "CustomMover"},
							{Name: "label", Type: "str"},
							{Name: "n", Type: "int"},
						},
					},
				},
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		// Valid units
		{name: "datetime.move years", code: `|| { .dt.move('years', 1); }`},
		{name: "datetime.move months", code: `|| { .dt.move('months', 2); }`},
		{name: "datetime.move weeks", code: `|| { .dt.move('weeks', -1); }`},
		{name: "timeval.move days", code: `|| { .tv.move('days', 3); }`},
		{name: "timeval.move hours", code: `|| { .tv.move('hours', 4); }`},
		{name: "task.again_in minutes", code: `|| { .tk.again_in('minutes', 5); }`},
		{name: "task.again_in seconds", code: `|| { .tk.again_in('seconds', 10); }`},

		// Dynamic variable (not a literal) is skipped
		{name: "datetime.move dynamic unit is valid", code: `|| { .dt.move(.unit, 1); }`},
		{name: "timeval.move dynamic unit is valid", code: `|| { .tv.move(.unit, 1); }`},
		{name: "task.again_in dynamic unit is valid", code: `|| { .tk.again_in(.unit, 1); }`},

		// Invalid / wrong casing / singular literals
		{
			name:     "datetime.move singular unit is rejected",
			code:     `|| { .dt.move('day', 1); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'move' invalid unit 'day'",
		},
		{
			name:     "timeval.move uppercase unit is rejected",
			code:     `|| { .tv.move('Days', 1); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'move' invalid unit 'Days'",
		},
		{
			name:     "task.again_in unknown unit is rejected",
			code:     `|| { .tk.again_in('millis', 500); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'again_in' invalid unit 'millis'",
		},

		// Custom type methods are untouched
		{name: "custom type move method is untouched", code: `|| { .custom.move('left', 1); }`},
		{name: "custom type again_in method is untouched", code: `|| { .custom.again_in('later', 1); }`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "type:Root.test", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_DateTimeReplaceRules(t *testing.T) {
	replaceParams := []schema.Param{
		{Name: "values", Type: "thing"},
	}
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"datetime": {
					Methods: map[string]*schema.Callable{
						"replace": {Name: "replace", Returns: "datetime", Params: replaceParams},
					},
				},
				"timeval": {
					Methods: map[string]*schema.Callable{
						"replace": {Name: "replace", Returns: "timeval", Params: replaceParams},
					},
				},
			},
		},
		Root: &schema.Root{
			Kind: "type",
			Name: "Root",
		},
		Types: map[string]*schema.TypeDef{
			"Root": {
				Fields: map[string]string{
					"dt":     "datetime",
					"tv":     "timeval",
					"opts":   "thing",
					"custom": "CustomDate",
				},
			},
			"CustomDate": {
				Methods: map[string]*schema.Callable{
					"replace": {
						Name:    "replace",
						Returns: "nil",
						Params: []schema.Param{
							{Name: "self", Type: "CustomDate"},
							{Name: "values", Type: "thing"},
						},
					},
				},
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		// Valid inline thing literals
		{
			name: "datetime.replace all valid fields",
			code: `|| { .dt.replace({year: 2026, month: 12, day: 22, hour: 10, minute: 30, second: 0}); }`,
		},
		{
			name: "timeval.replace subset of valid fields",
			code: `|| { .tv.replace({minute: 0, second: 0}); }`,
		},
		{
			name: "datetime.replace empty thing is valid",
			code: `|| { .dt.replace({}); }`,
		},

		// Dynamic variable (not an inline thing literal) is skipped
		{
			name: "datetime.replace dynamic variable is valid",
			code: `|| { .dt.replace(.opts); }`,
		},
		{
			name: "timeval.replace dynamic variable is valid",
			code: `|| { .tv.replace(.opts); }`,
		},

		// Unknown / typo fields
		{
			name:     "datetime.replace typo field is rejected",
			code:     `|| { .dt.replace({minute: 0, seond: 0}); }`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "'replace' unknown field 'seond' on datetime",
		},
		{
			name:     "timeval.replace unsupported field is rejected",
			code:     `|| { .tv.replace({year: 2025, msec: 0}); }`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "'replace' unknown field 'msec' on timeval",
		},

		// Custom type method is untouched
		{
			name: "custom type replace method is untouched",
			code: `|| { .custom.replace({seond: 0}); }`,
		},

		// Values must be type int
		{
			name:     "datetime.replace non-int field value is rejected",
			code:     `|| { .dt.replace({minute: '0'}); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'replace' field 'minute' on datetime: expected int, got str",
		},
		{
			name:     "timeval.replace bool field value is rejected",
			code:     `|| { .tv.replace({year: true}); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'replace' field 'year' on timeval: expected int, got bool",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "type:Root.test", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_BuiltinConstants(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Constants: map[string]string{
				"NO_IDS":  "int",
				"MATH_PI": "float",
			},
			Types: map[string]*schema.BuiltinType{
				"room": {
					Methods: map[string]*schema.Callable{
						"emit": {
							Name:    "emit",
							Returns: "nil",
							Params: []schema.Param{
								{Name: "arg1", Type: "(str | int)", Optional: true},
								{Name: "arg2", Type: "any", Optional: true},
								{Name: "arg3", Type: "any", Optional: true, Variadic: true},
							},
						},
					},
				},
			},
		},
		Root: &schema.Root{
			Kind: "type",
			Name: "Root",
		},
		Types: map[string]*schema.TypeDef{
			"Root": {
				Fields: map[string]string{
					"r": "room",
				},
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		vars     map[string]any
		wantCode string
		wantMsg  string
	}{
		{
			name: "NO_IDS constant is known int in room.emit",
			code: `|| { .r.emit(1, NO_IDS, 'ev'); }`,
		},
		{
			name: "MATH_PI constant is known float in arithmetic",
			code: `|| { MATH_PI * 2; }`,
		},
		{
			name:     "MATH_PI constant rejected in int-only position",
			code:     `|| { .r.emit(1, MATH_PI, 'ev'); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'emit' argument 2 (event_or_flags): expected (str | int), got float",
		},
		{
			name: "src.Vars overrides built-in constant",
			code: `|| { .r.emit(1, NO_IDS, 'ev'); }`,
			vars: map[string]any{
				"NO_IDS": "my_event",
			},
		},
		{
			name:     "unknown constant still reports unknown-var",
			code:     `|| { DOES_NOT_EXIST; }`,
			wantCode: CodeUnknownVar,
			wantMsg:  "variable `DOES_NOT_EXIST` is undefined",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "type:Root.test", Code: tc.code, Vars: tc.vars},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_TaskClosureMethod(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"task": {
					Methods: map[string]*schema.Callable{
						"closure": {Name: "closure", Returns: "closure"},
					},
				},
			},
		},
		Root: &schema.Root{
			Kind: "type",
			Name: "Root",
		},
		Types: map[string]*schema.TypeDef{
			"Root": {
				Fields: map[string]string{
					"tk": "task",
				},
			},
		},
	}

	diags := CheckAll(ifaces, []schema.Source{
		{Name: "type:Root.test", Code: `|| { c = .tk.closure(); c(); }`},
	})
	if len(diags) != 0 {
		t.Fatalf("expected no diagnostics, got %+v", diags)
	}
}

func TestCheckAll_ThingSearchRules(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: &schema.Builtins{
			Types: map[string]*schema.BuiltinType{
				"thing": {
					Methods: map[string]*schema.Callable{
						"search": {
							Name:    "search",
							Returns: "list<{parent: (thing | typed), parent_type: str, key: str, key_type: str}>",
							Params: []schema.Param{
								{Name: "needle", Type: "(thing | typed)"},
								{Name: "options", Type: "thing", Optional: true},
							},
						},
					},
				},
				"typed": {
					Methods: map[string]*schema.Callable{
						"search": {
							Name:    "search",
							Returns: "list<{parent: (thing | typed), parent_type: str, key: str, key_type: str}>",
							Params: []schema.Param{
								{Name: "needle", Type: "(thing | typed)"},
								{Name: "options", Type: "thing", Optional: true},
							},
						},
					},
				},
			},
		},
		Root: &schema.Root{
			Kind: "type",
			Name: "Root",
		},
		Types: map[string]*schema.TypeDef{
			"Root": {
				Fields: map[string]string{
					"t":      "thing",
					"u":      "User",
					"needle": "thing",
					"opts":   "thing",
					"custom": "CustomSearchable",
				},
			},
			"User": {
				Fields: map[string]string{
					"name": "str",
				},
			},
			"CustomSearchable": {
				Methods: map[string]*schema.Callable{
					"search": {
						Name:    "search",
						Returns: "nil",
						Params: []schema.Param{
							{Name: "self", Type: "CustomSearchable"},
							{Name: "needle", Type: "thing"},
							{Name: "options", Type: "thing", Optional: true},
						},
					},
				},
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		// Omitted and valid options
		{
			name: "thing.search omitted options is valid",
			code: `|| { .t.search(.needle); }`,
		},
		{
			name: "thing.search empty options is valid",
			code: `|| { .t.search(.needle, {}); }`,
		},
		{
			name: "thing.search partial options (deep only) is valid",
			code: `|| { .t.search(.needle, {deep: 5}); }`,
		},
		{
			name: "thing.search partial options (limit only) is valid",
			code: `|| { .t.search(.needle, {limit: 10}); }`,
		},
		{
			name: "thing.search both options is valid",
			code: `|| { .t.search(.needle, {deep: 5, limit: 10}); }`,
		},
		{
			name: "thing.search dynamic options variable is skipped",
			code: `|| { .t.search(.needle, .opts); }`,
		},

		// Custom type without its own search method (inherits thing.search)
		{
			name: "User.search valid partial options",
			code: `|| { .u.search(.needle, {deep: 5}); }`,
		},
		{
			name:     "User.search unknown option key is rejected",
			code:     `|| { .u.search(.needle, {depth: 5}); }`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "'search' unknown option 'depth'",
		},
		{
			name:     "User.search non-int limit value is rejected",
			code:     `|| { .u.search(.needle, {limit: '10'}); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'search' option 'limit'",
		},

		// Unknown option keys
		{
			name:     "thing.search unknown option key is rejected",
			code:     `|| { .t.search(.needle, {depth: 5}); }`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "'search' unknown option 'depth' on thing",
		},

		// Non-int option values
		{
			name:     "thing.search non-int deep value is rejected",
			code:     `|| { .t.search(.needle, {deep: '5'}); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'search' option 'deep' on thing: expected int, got str",
		},
		{
			name:     "thing.search bool limit value is rejected",
			code:     `|| { .t.search(.needle, {limit: true}); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'search' option 'limit' on thing: expected int, got bool",
		},

		// Custom type with its own search method is untouched
		{
			name: "custom type search method is untouched",
			code: `|| { .custom.search(.needle, {depth: 'any'}); }`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "type:Root.test", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && strings.Contains(d.Message, tc.wantMsg) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}
