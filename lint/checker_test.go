package lint

import (
	"fmt"
	"strings"
	"testing"

	"github.com/thingsdb/ThingsLint/internal/lexer"
	"github.com/thingsdb/ThingsLint/internal/parser"
	"github.com/thingsdb/ThingsLint/schema"
)

func testInterfaces() *schema.Interfaces {
	return &schema.Interfaces{
		Builtins: loadTestBuiltins(),
		Types: map[string]*schema.TypeDef{
			"User": {
				Kind: "type",
				Name: "User",
				Fields: map[string]string{
					"name": "str",
				},
				Methods: map[string]*schema.Callable{
					"get_name": {
						Name:    "get_name",
						Returns: "str",
						Params: []schema.Param{
							{Name: "this", Type: "User"},
						},
					},
				},
			},
		},
		Procedures: map[string]*schema.Callable{
			"read_only": {
				Name:    "read_only",
				Returns: "str",
				WSE:     false,
			},
		},
	}
}

func TestCheckAll_WSEInNonWSE(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Procedures = map[string]*schema.Callable{
		"read_only": {
			Name:    "read_only",
			Returns: "str",
			WSE:     false,
		},
		"do_write": {
			Name:    "do_write",
			Returns: "nil",
			WSE:     true,
		},
	}
	sources := []schema.Source{
		{
			Name:   "procedure:read_only",
			Code:   `do_write(); 'ok';`,
			IsFile: false,
		},
	}

	diags := CheckAll(ifaces, sources)
	found := false
	for _, d := range diags {
		if strings.Contains(d.Message, "cannot call wse 'do_write'") &&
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
	ifaces.WPONames = []string{"UserPublic"}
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
	ifaces.WPONames = []string{"UserPublic"}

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

	sources := []schema.Source{
		{
			Name: "type:Root.inspect_dict",
			Code: `|| {
				this.users_by_id.map(|k, v| v.name);
				this.users_by_id.each(|k, v| v.nmae);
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

	sources := []schema.Source{
		{
			Name: "type:Root.inspect_set_and_thing",
			Code: `|| {
				this.user_set.find(|v| v.name == 'Alice');
				this.user_set.each(|v| v.nmae);
				this.user_set.find(|v: SomeOther| v.name);
				this.meta.each(|k, v| k);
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

	sources := []schema.Source{
		{
			Name: "type:Root.test_push",
			Code: `|| {
				this.nums.push();
				this.nums.push(1);
				this.nums.push(1, 2, 3, 4);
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

	sources := []schema.Source{
		{
			Name: "type:Root.test_specialize",
			Code: `|| {
				this.users.push(User{name: 'Alice'});
				this.users.push(1);
				this.users.unshift(1);
				this.user_set.add(1);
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

	sources := []schema.Source{
		{
			Name: "query.ti",
			Code: `
				.userss;
				.users.push(1);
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
				.alice.name;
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

	sources := []schema.Source{
		{
			Name: "query.ti",
			Code: `
				.userss;
				.users.push(1);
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
				6 + "f";
				[1] + [2];
				.a + .b;

				1 << "a";
				1 < "a";

				6 + 2;
				6 + 2.5;
				"a" + "b";
				"a" * 3;
				10 / 2;
				10 % 3;

				1 & 2;
				1 | 2;
				1 ^ 2;
				1 << 2;

				.a | .b;
				.a & .b;
				.a - .b;
				.a ^ .b;
				.a <= .b;
				.a < .b;
				.a >= .b;
				.a > .b;
				datetime() < timeval();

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
		"`*` not supported between `str` and `int`",
		"`<=>` not supported between `int` and `str`",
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

	sources := []schema.Source{
		{
			Name: "query.ti",
			Code: `
				.users[0].name;
				.users[0].nmae;

				.users[0:2].push(User{name: 'Alice'});
				.users[0:2].push(1);

				.user_map["alice"].name;
				.user_map["alice"].age;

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
					fut(|| {
						fut(|| {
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
			name: "fut callback (including nested) excludes WSE",
			src: schema.Source{
				Name: "procedure:read_only_proc",
				Code: `
					fut(|| {
						fut(|| {
							wse();
						});
						wse();
					});
				`,
			},
			want: nil,
		},
		{
			name: "future callback excludes WSE and emits deprecated",
			src: schema.Source{
				Name: "procedure:read_only_proc",
				Code: `
					future(|| {
						wse();
					});
				`,
			},
			want: []string{
				"'future' is deprecated; use 'fut(callback, [args])' instead",
			},
		},
		{
			name: "fut callback (including nested) excludes WSE",
			src: schema.Source{
				Name: "procedure:read_only_proc",
				Code: `
					fut(|| {
						fut(|| {
							create_user("alice");
						});
						create_user("bob");
					});
				`,
			},
			want: nil,
		},
		{
			name: "future callback excludes WSE and emits deprecated",
			src: schema.Source{
				Name: "procedure:read_only_proc",
				Code: `
					future(|| {
						create_user("alice");
					});
				`,
			},
			want: []string{
				"'future' is deprecated; use 'fut(callback, [args])' instead",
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

func TestCheckAll_StoredCollectionPushSatisfiesWSE(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: loadTestBuiltins(),
		Root:     &schema.Root{Kind: "thing"},
		Types: map[string]*schema.TypeDef{
			"Widget": {
				Name: "Widget",
				Methods: map[string]*schema.Callable{
					"_set_options": {Name: "_set_options", Returns: "nil", WSE: true},
					"_set_widgets": {Name: "_set_widgets", Returns: "nil", WSE: true},
					"wrap":         {Name: "wrap", Returns: "nil", WSE: true},
				},
			},
		},
	}

	tests := []struct {
		name string
		src  schema.Source
		want []string
	}{
		{
			name: "property-chain push satisfies WSE for earlier widget calls",
			src: schema.Source{
				Name: "procedure:build_widget",
				Code: `|parent, widget| {
	p = thing(parent);
	w = Widget{};
	w._set_options(widget);
	w._set_widgets(widget);
	p.widgets.push(w);
	w.wrap('_Widget');
}`,
			},
			want: nil,
		},
		{
			name: "plain local push still does not satisfy WSE",
			src: schema.Source{
				Name: "procedure:build_widget",
				Code: `|parent, widget| {
	arr = [1, 2];
	arr.push(3);
	w = Widget{};
	w._set_options(widget);
}`,
			},
			want: []string{
				"'_set_options' has side-effects (wse); missing '!'",
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{tc.src})
			if len(tc.want) == 0 {
				for _, d := range diags {
					if d.Code == CodeWSEMissingBang {
						t.Fatalf("unexpected %s diagnostic: %+v", CodeWSEMissingBang, d)
					}
				}
				return
			}
			for _, want := range tc.want {
				found := false
				for _, d := range diags {
					if strings.Contains(d.Message, want) {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("expected diagnostic containing %q, got %+v", want, diags)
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
	ifaces := testInterfaces()
	ifaces.Types = map[string]*schema.TypeDef{
		"Empty": {},
		"User": {
			Fields: map[string]string{"name": "str"},
		},
	}
	ifaces.WPONames = []string{"UserView"}
	ifaces.Enums = map[string]*schema.EnumDef{
		"Color": {Members: map[string]any{"Red": 1}},
	}

	tests := []struct {
		name    string
		code    string
		wantSub string
	}{
		{name: "unknown type reports error", code: `RRR{};`, wantSub: "unknown type or enum 'RRR'"},
		{name: "known type with nil fields is allowed", code: `Empty{};`},
		{name: "known type is allowed", code: `User{name: "Alice"};`},
		{name: "wrap-only type is rejected", code: `UserView{};`, wantSub: "cannot instantiate wrap-only type 'UserView'"},
		{name: "valid enum member is allowed", code: `Color{Red};`},
		{name: "empty enum is rejected", code: `Color{};`, wantSub: "enum 'Color' requires a member name"},
		{name: "unknown enum member is rejected", code: `Color{Blue};`, wantSub: "unknown member 'Blue' on enum 'Color'"},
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
	ifaces := testInterfaces()
	ifaces.Types = map[string]*schema.TypeDef{
		"User": {
			Fields: map[string]string{
				"name": "str",
			},
			Methods: map[string]*schema.Callable{
				"len": {
					Returns: "str",
					Params: []schema.Param{
						{Name: "this", Type: "User"},
						{Name: "extra", Type: "int"},
					},
				},
				"greet": {
					Returns: "str",
					Params: []schema.Param{
						{Name: "this", Type: "User"},
						{Name: "prefix", Type: "str"},
					},
				},
			},
		},
	}

	tests := []struct {
		name    string
		code    string
		wantSub string
	}{
		{name: "built-in typed.len() wins with 0 args", code: `u = User{name: "Alice"}; u.len();`},
		{name: "custom len signature is shadowed by typed.len()", code: `u = User{name: "Alice"}; u.len(1);`, wantSub: "'len' expects 0 argument(s), got 1"},
		{name: "typed.assign() takes 1 arg and does not strip it as this", code: `u = User{name: "Alice"}; u.assign({name: "Bob"});`},
		{name: "thing-only method clear() is rejected on custom type", code: `u = User{name: "Alice"}; u.clear();`, wantSub: "unknown method 'clear' on type 'User'"},
		{name: "non-shadowed custom method still works", code: `u = User{name: "Alice"}; u.greet("Hi");`},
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
	ifaces := testInterfaces()
	ifaces.Types = map[string]*schema.TypeDef{
		"User": {Fields: map[string]string{"name": "str"}},
	}
	ifaces.WPONames = []string{"UserView"}
	ifaces.Enums = map[string]*schema.EnumDef{
		"Role": {Members: map[string]any{"Admin": 1}},
	}

	tests := []struct {
		name    string
		code    string
		wantSub string
	}{
		{name: "type default constructor", code: `u = User(); u.name;`},
		{name: "type cast from int", code: `u = User(42); u.name;`},
		{name: "type cast from thing", code: `u = User({name: "Alice"}); u.name;`},
		{name: "type return inference catches unknown property", code: `u = User(); u.missing;`, wantSub: "unknown property 'missing' on type 'User'"},
		{name: "type cast rejects invalid arg type", code: `User("bad");`, wantSub: "'User' argument 1 (value): expected (thing | int), got str"},
		{name: "enum default constructor", code: `Role();`},
		{name: "enum cast from str", code: `Role("admin");`},
		{name: "enum rejects too many args", code: `Role(1, 2);`, wantSub: "'Role' expects 0 to 1 argument(s), got 2"},
		{name: "wrap-only type cannot be called", code: `UserView();`, wantSub: "unknown function 'UserView'"},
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
	ifaces := testInterfaces()
	ifaces.Types = map[string]*schema.TypeDef{
		"User": {
			Fields: map[string]string{"name": "str"},
			Methods: map[string]*schema.Callable{
				"touch": {
					Returns: "self",
					Params:  []schema.Param{{Name: "this", Type: "User"}},
				},
				"maybe_self": {
					Returns: "(self | nil)",
					Params:  []schema.Param{{Name: "this", Type: "User"}},
				},
			},
		},
	}

	tests := []struct {
		name    string
		src     schema.Source
		wantSub string
	}{
		{name: "assign returns self for chained valid property", src: schema.Source{Name: "test.ti", Code: `u = User{name: "Alice"}; u.assign({name: "Bob"}).name;`}},
		{name: "assign returns self and catches unknown chained property", src: schema.Source{Name: "test.ti", Code: `u = User{name: "Alice"}; u.assign({name: "Bob"}).missing;`}, wantSub: "unknown property 'missing' on type 'User'"},
		{name: "method body returning this matches self return type", src: schema.Source{Name: "type:User.touch", Code: `return this;`}},
		{name: "method body returning wrong type fails self return check", src: schema.Source{Name: "type:User.touch", Code: `return "oops";`}, wantSub: "closure return type mismatch: expected User, got str"},
		{name: "method body returning nil matches (self | nil)", src: schema.Source{Name: "type:User.maybe_self", Code: `return nil;`}},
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
	ifaces := testInterfaces()
	ifaces.Enums = map[string]*schema.EnumDef{
		"Role": {
			Members: map[string]any{"Admin": 1, "Guest": 2},
			Methods: map[string]*schema.Callable{
				"value": {
					Returns: "str",
					Params: []schema.Param{
						{Name: "this", Type: "Role"},
						{Name: "extra", Type: "int"},
					},
				},
				"label": {
					Returns: "str",
					Params: []schema.Param{
						{Name: "this", Type: "Role"},
						{Name: "prefix", Type: "str"},
					},
				},
			},
		},
	}

	tests := []struct {
		name    string
		code    string
		wantSub string
	}{
		{name: "built-in enum.value() resolves on Role()", code: `Role().value();`},
		{name: "built-in enum.name() resolves on Role{Admin}", code: `Role{Admin}.name();`},
		{name: "custom value signature is shadowed by enum.value()", code: `Role().value(1);`, wantSub: "'value' expects 0 argument(s), got 1"},
		{name: "non-shadowed custom enum method still works", code: `Role().label("Role: ");`},
		{name: "unknown method on enum is rejected", code: `Role().nope();`, wantSub: "unknown method 'nope' on type 'Role'"},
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
	ifaces := testInterfaces()

	tests := []struct {
		name    string
		src     schema.Source
		wantSub string
	}{
		{name: "local typed closure variable called with valid arg", src: schema.Source{Name: "test.ti", Code: "greet = |name: str| -> (str) `Hello {name}`; greet(\"Iris\");"}},
		{name: "local typed closure variable rejects wrong arg type", src: schema.Source{Name: "test.ti", Code: "greet = |name: str| -> (str) `Hello {name}`; greet(1);"}, wantSub: "'greet' argument 1 (arg1): expected str, got int"},
		{name: "local typed closure variable rejects missing arg", src: schema.Source{Name: "test.ti", Code: "greet = |name: str| -> (str) `Hello {name}`; greet();"}, wantSub: "'greet' expects 1 argument(s), got 0"},
		{name: "local typed closure variable rejects extra arg", src: schema.Source{Name: "test.ti", Code: "greet = |name: str| -> (str) `Hello {name}`; greet(\"Iris\", \"Bob\");"}, wantSub: "'greet' expects 1 argument(s), got 2"},
		{name: "local zero-arg closure variable is callable", src: schema.Source{Name: "test.ti", Code: "ping = || 1; ping();"}},
		{name: "local zero-arg closure variable rejects unexpected arg", src: schema.Source{Name: "test.ti", Code: "ping = || 1; ping(42);"}, wantSub: "'ping' expects 0 argument(s), got 1"},
		{name: "local multi-param closure checks second arg type", src: schema.Source{Name: "test.ti", Code: "add = |a: int, b: int| a + b; add(1, \"two\");"}, wantSub: "'add' argument 2 (arg2): expected int, got str"},
		{name: "closure-typed parameter accepts any args", src: schema.Source{Name: "test.ti", Code: "|cb: closure| { cb(); cb(1, \"two\", true); };"}},
		{name: "unknown function is still rejected", src: schema.Source{Name: "test.ti", Code: `nope("Iris");`}, wantSub: "unknown function 'nope'"},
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
	ifaces := testInterfaces()
	ifaces.Types = map[string]*schema.TypeDef{
		"User": {Fields: map[string]string{"name": "str"}},
	}
	ifaces.Root = &schema.Root{
		Kind: "thing",
		Keys: map[string]string{"users": "list<User>"},
	}

	tests := []struct {
		name    string
		code    string
		wantSub string
	}{
		{name: "valid property on list.find result", code: `.users.find(|x, y| x).name;`},
		{name: "unknown property on list.find result is rejected", code: `.users.find(|x, y| x).x;`, wantSub: "unknown property 'x' on type '(User | nil)'"},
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
	ifaces := testInterfaces()
	ifaces.Modules = map[string]*schema.ModuleDef{
		"mysqlendpoint": {
			Kind: "module",
			Name: "mysqlendpoint",
			Methods: map[string]*schema.Callable{
				"info": {
					Returns: "future<any>",
					Params:  []schema.Param{{Name: "encryption_key", Type: "any"}},
				},
				"reload": {
					Returns: "future<any>",
					Params:  []schema.Param{},
				},
			},
		},
	}

	tests := []struct {
		name    string
		code    string
		wantSub string
	}{
		{name: "valid module call with arg and chained then/else", code: `mysqlendpoint.info("secret").then(|res| res).else(|err| err);`},
		{name: "valid zero-arg module call", code: `mysqlendpoint.reload();`},
		{name: "missing required module arg", code: `mysqlendpoint.info();`, wantSub: "expects 1 argument(s), got 0"},
		{name: "unexpected arg on zero-arg module method", code: `mysqlendpoint.reload(1);`, wantSub: "expects 0 argument(s), got 1"},
		{name: "unknown module method", code: `mysqlendpoint.nope();`, wantSub: "unknown method 'nope'"},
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
	ifaces := testInterfaces()
	ifaces.Types = map[string]*schema.TypeDef{
		"User": {Fields: map[string]string{"name": "str"}},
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
	ifaces := testInterfaces()
	ifaces.Types = map[string]*schema.TypeDef{
		"User": {Fields: map[string]string{"name": "str"}},
		"Root": {
			Fields: map[string]string{"users": "list<User>"},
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
	}

	tests := []struct {
		name     string
		src      schema.Source
		wantCode string
		wantMsg  string
	}{
		{
			name: "valid live method closure returning declared type",
			src:  schema.Source{Name: "type:Root.add_user", Code: `|this, name: str| -> (User) { User{name: name}; }`},
		},
		{
			name:     "live method closure with wrong body return type",
			src:      schema.Source{Name: "type:Root.add_user", Code: `|this, name: str| -> (User) { 123; }`},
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
	ifaces := testInterfaces()
	ifaces.Enums = map[string]*schema.EnumDef{
		"Role": {
			Methods: map[string]*schema.Callable{
				"len": {
					Returns: "int",
					Params: []schema.Param{
						{Name: "this", Type: "(int | float | str | bytes)"},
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
		{name: "known method on one union member", code: `|this| -> (int) { this.len(); }`},
		{
			name:     "unknown method on all union members",
			code:     `|this| -> (int) { this.nope(); }`,
			wantCode: CodeUnknownMethod,
			wantMsg:  "unknown method 'nope' on type '(int | float | str | bytes)'",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "enum:Role.len", Code: tc.code}})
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
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {Fields: map[string]string{"dt": "datetime"}},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{name: "valid property on inline thing union return", code: `x = .dt.extract(); x.year;`},
		{name: "valid chained property access", code: `.dt.extract().month;`},
		{
			name:     "unknown property on inline thing union return",
			code:     `x = .dt.extract(); x.f;`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "unknown property 'f' on type '(int | {day: int, gmt_offset: int, hour: int, minute: int, month: int, second: int, year: int})'",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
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
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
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
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{name: "valid method on tuple element 0 (str)", code: `ret = .get_name_len("Iris"); ret[0].upper();`},
		{name: "valid method on tuple element 1 (int)", code: `ret = .get_name_len("Iris"); ret[1].bit_count();`},
		{
			name:     "unknown method on tuple element 0",
			code:     `ret = .get_name_len("Iris"); ret[0].bit_count();`,
			wantCode: CodeUnknownMethod,
			wantMsg:  "unknown method 'bit_count' on type 'str'",
		},
		{name: "chained indexing directly on call return", code: `.get_name_len("Iris")[0].upper();`},
		{name: "assignment to tuple element", code: `ret = .get_name_len("Iris"); ret[0] = "New";`},
		{name: "non-literal index falls back without false error", code: `ret = .get_name_len("Iris"); i = 0; ret[i].upper();`},
		{name: "expression index falls back without false error", code: `ret = .get_name_len("Iris"); ret[0 + 1].bit_count();`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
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
	ifaces := testInterfaces()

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
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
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
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {Fields: map[string]string{"lookup": "dict<uuid:str>"}},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{name: "dict.del returns value type str, adding int errors", code: `x = .lookup.del(uuid(u)); x + 4;`, wantCode: CodeInvalidBinOp, wantMsg: "`+` not supported between `str` and `int`"},
		{name: "dict.del returns value type str, concatenating str is valid", code: `x = .lookup.del(uuid(u)); x + "!";`},
		{name: "dict.get returns value type str, adding int errors", code: `x = .lookup.get(uuid(u)); x + 4;`, wantCode: CodeInvalidBinOp, wantMsg: "`+` not supported between `(str | nil)` and `int`"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code, Vars: map[string]any{"u": "as_uuid"}}})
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
	ifaces := testInterfaces()
	ifaces.Modules = map[string]*schema.ModuleDef{
		"mysqlendpoint": {
			Methods: map[string]*schema.Callable{
				"info": {
					Returns: "future",
					Params:  []schema.Param{{Name: "key", Type: "str"}},
				},
			},
		},
	}

	tests := []struct {
		name    string
		code    string
		vars    map[string]any
		wantVar string
	}{
		{name: "variable injected via Source.Vars", code: "limit + 1;", vars: map[string]any{"limit": 0}},
		{name: "unknown variable even when Source.Vars has other keys", code: "limit + missing;", vars: map[string]any{"limit": 0}, wantVar: "missing"},
		{name: "module name is not reported as unknown-var", code: "mysqlendpoint.info('k');"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code, Vars: tc.vars}})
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
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {Fields: map[string]string{"d": "dict<uuid:str>"}},
	}

	tests := []struct {
		name     string
		code     string
		vars     map[string]any
		wantCode string
		wantMsg  string
	}{
		{name: "vmap closure receives V (str) and returns dict<K:str> from hint", code: `r = .d.vmap(|v| -> (str) v.upper()); r.get(uuid(u)) + "!";`, vars: map[string]any{"u": "as_uuid"}},
		{name: "vmap with str return hint yields dict<uuid:str>, adding int to value errors", code: `r = .d.vmap(|v| -> (str) v.upper()); r.get(uuid(u)) + 4;`, vars: map[string]any{"u": "as_uuid"}, wantCode: CodeInvalidBinOp, wantMsg: "`+` not supported between `(str | nil)` and `int`"},
		{name: "vmap without return hint yields dict<uuid:any>", code: `r = .d.vmap(|v| 123); r.get(uuid(u)) + 4;`, vars: map[string]any{"u": "as_uuid"}},
		{name: "vmap passes V (str) to callback, invalid op on v errors", code: `.d.vmap(|v| v + 4);`, wantCode: CodeInvalidBinOp, wantMsg: "`+` not supported between `str` and `int`"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code, Vars: tc.vars}})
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
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {
			Fields: map[string]string{
				"lookup":  "dict<uuid:str>",
				"numbers": "list<int>",
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		// dict
		{name: "dict.copy preserves dict<K:V>", code: `c = .lookup.copy(); c.values()[0] + "!";`},
		{name: "dict.copy preserves dict<K:V> and catches invalid binop on value", code: `c = .lookup.copy(); c.values()[0] + 4;`, wantCode: CodeInvalidBinOp, wantMsg: "`+` not supported between `str` and `int`"},
		{name: "dict.filter preserves dict<K:V>", code: `f = .lookup.filter(|k, v| v == "a"); f.set(uuid(u), "b");`},
		{name: "dict.restriction returns [str, str]", code: `r = .lookup.restriction(); r[0] + r[1];`},
		{name: "dict.restriction element 0 is str, adding int errors", code: `r = .lookup.restriction(); r[0] + 1;`, wantCode: CodeInvalidBinOp, wantMsg: "`+` not supported between `str` and `int`"},
		{name: "dict.values returns list<V>, adding int to element errors", code: `vs = .lookup.values(); vs[0] + 1;`, wantCode: CodeInvalidBinOp, wantMsg: "`+` not supported between `str` and `int`"},
		// list
		{name: "list.choice returns T (int)", code: `.numbers.choice() + 1;`},
		{name: "list.choice returns T (int), adding str errors", code: `.numbers.choice() + "x";`, wantCode: CodeInvalidBinOp, wantMsg: "`+` not supported between `int` and `str`"},
		{name: "list.copy preserves list<T>", code: `c = .numbers.copy(); c[0] + 1;`},
		{name: "list.copy preserves list<T> and catches invalid binop", code: `c = .numbers.copy(); c[0] + "x";`, wantCode: CodeInvalidBinOp, wantMsg: "`+` not supported between `int` and `str`"},
		{name: "list.extend accepts list<int>", code: `.numbers.extend([5, 6, 8]);`},
		{name: "list.map_id returns list<int>", code: `ids = .numbers.map_id(); ids[0] + 1;`},
		{name: "list.extend accepts empty list", code: `.numbers.extend([]);`},
		{name: "list.extend rejects mixed list<(int | str)> on list<int>", code: `.numbers.extend([5, 6, 'c']);`, wantCode: CodeTypeMismatch, wantMsg: "expected (list<int> | tuple<int>), got list<(int | str)>"},
		{name: "list.extend rejects list<str> on list<int>", code: `.numbers.extend(['a', 'b']);`, wantCode: CodeTypeMismatch, wantMsg: "expected (list<int> | tuple<int>), got list<str>"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code, Vars: map[string]any{"u": "as_uuid"}}})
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
	ifaces := testInterfaces()
	ifaces.Types = map[string]*schema.TypeDef{
		"User": {Fields: map[string]string{"name": "str", "age": "int"}},
	}

	tests := []struct {
		name     string
		code     string
		vars     map[string]any
		wantCode string
		wantMsg  string
	}{
		{name: "int.of_type allows valid field on narrowed type", code: `u = (5).of_type('User'); u.name + '!';`},
		{name: "int.of_type catches unknown field on narrowed type", code: `u = (5).of_type('User'); u.namee;`, wantCode: CodeUnknownProperty, wantMsg: "namee"},
		{name: "int.of_type catches invalid binop on narrowed field", code: `u = (5).of_type('User'); u.name + 1;`, wantCode: CodeInvalidBinOp, wantMsg: "`+` not supported between `str` and `int`"},
		{name: "int.of_type with dynamic variable falls back cleanly", code: `u = (5).of_type(t); u.anything;`, vars: map[string]any{"t": "str"}},
		{
			name: "list.map_type narrows to list<User> for indexing and loops",
			code: `
users = [1, 2].map_type('User');
users[0].name + '!';
for (u in users) {
    u.age + 1;
};`,
		},
		{name: "list.map_type catches unknown field on element", code: `users = [1, 2].map_type('User'); users[0].namee;`, wantCode: CodeUnknownProperty, wantMsg: "namee"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code, Vars: tc.vars}})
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
	ifaces := testInterfaces()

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
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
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
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {
			Fields: map[string]string{
				"user_or_nil": "(User | nil)",
				"user_or_err": "(User | error)",
			},
		},
		"User": {Fields: map[string]string{"name": "str", "age": "int"}},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{name: "if (!is_nil(x)) narrows (User | nil) to User", code: `|| { u = .user_or_nil; if (!is_nil(u)) { u.name + '!'; }; }`},
		{name: "if (!is_nil(x)) still catches typo on narrowed User", code: `|| { u = .user_or_nil; if (!is_nil(u)) { u.nmae; }; }`, wantCode: CodeUnknownProperty, wantMsg: "unknown property 'nmae' on type 'User'"},
		{name: "if (is_nil(x)) else narrows else branch to User", code: `|| { u = .user_or_nil; if (is_nil(u)) { 'missing'; } else { u.age + 1; }; }`},
		{name: "if (is_nil(x)) else catches invalid binop on narrowed field", code: `|| { u = .user_or_nil; if (is_nil(u)) { 'missing'; } else { u.name + 1; }; }`, wantCode: CodeInvalidBinOp, wantMsg: "`+` not supported between `str` and `int`"},
		{name: "if (!is_err(x)) narrows (User | error) to User", code: `|| { u = .user_or_err; if (!is_err(u)) { u.name + '!'; }; }`},
		{name: "if (!is_err(x)) catches unknown property on narrowed User", code: `|| { u = .user_or_err; if (!is_err(u)) { u.nmae; }; }`, wantCode: CodeUnknownProperty, wantMsg: "unknown property 'nmae' on type 'User'"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "type:Root.test", Code: tc.code}})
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
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {
			Fields: map[string]string{
				"str_or_nil":   "(str | nil)",
				"float_or_nil": "(float | nil)",
				"arr_or_nil":   "(list | tuple | nil)",
				"raw_or_int":   "(str | bytes | mpdata | int)",
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{name: "is_email narrows positive branch to str", code: `|| { x = .str_or_nil; if (is_email(x)) { x + '!'; }; }`},
		{name: "!is_email does NOT strip str from (str | nil)", code: `|| { x = .str_or_nil; if (!is_email(x)) { x + 1; }; }`, wantCode: CodeInvalidBinOp, wantMsg: "`+` not supported between `(str | nil)` and `int`"},
		{name: "is_email else branch does NOT strip str from (str | nil)", code: `|| { x = .str_or_nil; if (is_email(x)) { 'ok'; } else { x + 1; }; }`, wantCode: CodeInvalidBinOp, wantMsg: "`+` not supported between `(str | nil)` and `int`"},
		{name: "!is_nan does NOT strip float from (float | nil)", code: `|| { x = .float_or_nil; if (!is_nan(x)) { x + '!'; }; }`, wantCode: CodeInvalidBinOp, wantMsg: "`+` not supported between `(float | nil)` and `str`"},
		{name: "!is_array strips list and tuple leaving nil", code: `|| { x = .arr_or_nil; if (!is_array(x)) { x + 1; }; }`, wantCode: CodeInvalidBinOp, wantMsg: "`+` not supported between `nil` and `int`"},
		{name: "!is_raw strips str, bytes, mpdata leaving int", code: `|| { x = .raw_or_int; if (!is_raw(x)) { x + 1; }; }`},
		{name: "is_raw positive branch catches int-only binop", code: `|| { x = .raw_or_int; if (is_raw(x)) { x + 1; }; }`, wantCode: CodeInvalidBinOp, wantMsg: "`+` not supported between `(str | bytes | mpdata)` and `int`"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "type:Root.test", Code: tc.code}})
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
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {
			Fields: map[string]string{
				"nums": "list<int>",
				"pair": "tuple<int>",
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{name: "no arguments is valid", code: `|| { .nums.sort(); }`},
		{name: "single bool reverse argument is valid", code: `|| { .nums.sort(true); }`},
		{name: "1-arg closure with reverse is valid", code: `|| { .nums.sort(|x| x, true); }`},
		{name: "2-arg comparator returning int is valid", code: `|| { .nums.sort(|a, b| a <=> b); }`},
		{name: "2-arg comparator with explicit int return hint is valid", code: `|| { .nums.sort(|a, b| -> (int) { a <=> b }); }`},
		{name: "bool followed by second argument is rejected", code: `|| { .nums.sort(true, false); }`, wantCode: CodeTypeMismatch, wantMsg: "'sort' cannot take a second argument when the first argument is a bool"},
		{name: "2-arg comparator with reverse is rejected on list", code: `|| { .nums.sort(|a, b| a <=> b, true); }`, wantCode: CodeTypeMismatch, wantMsg: "'sort' cannot use the 'reverse' argument with a 2-argument comparator closure"},
		{name: "2-arg comparator with reverse is rejected on tuple", code: `|| { .pair.sort(|a, b| a <=> b, true); }`, wantCode: CodeTypeMismatch, wantMsg: "'sort' cannot use the 'reverse' argument with a 2-argument comparator closure"},
		{name: "2-arg comparator returning bool is rejected", code: `|| { .nums.sort(|a, b| a < b); }`, wantCode: CodeTypeMismatch, wantMsg: "'sort' 2-argument comparator closure must return int, got bool"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "type:Root.test", Code: tc.code}})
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
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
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
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{name: "event only is valid", code: `|| { .ch.emit('my-event'); }`},
		{name: "event with extra args is valid", code: `|| { .ch.emit('my-event', 1, 'ok', true); }`},
		{name: "deep and event is valid", code: `|| { .ch.emit(2, 'my-event'); }`},
		{name: "deep, event, and extra args is valid", code: `|| { .ch.emit(2, 'my-event', 42, 'data'); }`},
		{name: "deep, flags, and event is valid", code: `|| { .ch.emit(2, 1, 'my-event'); }`},
		{name: "deep, flags, event, and extra args is valid", code: `|| { .ch.emit(2, 1, 'my-event', 'payload'); }`},
		{name: "deep without event is rejected", code: `|| { .ch.emit(2); }`, wantCode: CodeWrongArity, wantMsg: "'emit' with a 'deep' argument requires an event name"},
		{name: "deep and flags without event is rejected", code: `|| { .ch.emit(2, 1); }`, wantCode: CodeWrongArity, wantMsg: "'emit' with 'deep' and 'flags' arguments requires an event name"},
		{name: "deep, flags, and non-str event is rejected", code: `|| { .ch.emit(2, 1, 123); }`, wantCode: CodeTypeMismatch, wantMsg: "'emit' argument 3 (event): expected str, got int"},
		{name: "deep followed by bool is rejected", code: `|| { .ch.emit(2, true); }`, wantCode: CodeTypeMismatch, wantMsg: "'emit' argument 2 (event_or_flags): expected (str | int), got bool"},
		{name: "custom type emit method is untouched", code: `|| { .custom.emit(2); }`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "type:Root.test", Code: tc.code}})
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
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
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
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{name: "str pattern with str replacement is valid", code: `|| { .s.replace('blue', 'black'); }`},
		{name: "str pattern with positive limit is valid", code: `|| { .s.replace('white', 'black', 1); }`},
		{name: "str pattern with negative limit is valid", code: `|| { .s.replace('red', 'black', -1); }`},
		{name: "closure returning str is valid", code: `|| { .s.replace('a', || 'b'); }`},
		{name: "closure with explicit str return hint is valid", code: `|| { .s.replace('a', |start, end| -> (str) { 'b' }); }`},
		{name: "closure returning int is rejected", code: `|| { .s.replace('a', || 123); }`, wantCode: CodeTypeMismatch, wantMsg: "'replace' replacement closure must return str, got int"},
		{name: "closure returning bool with params is rejected", code: `|| { .s.replace('a', |start, end| true); }`, wantCode: CodeTypeMismatch, wantMsg: "'replace' replacement closure must return str, got bool"},
		{name: "closure with explicit non-str return hint is rejected", code: `|| { .s.replace('a', || -> (int) { 42 }); }`, wantCode: CodeTypeMismatch, wantMsg: "'replace' replacement closure must return str, got int"},
		{name: "custom type replace method is untouched", code: `|| { .custom.replace('a', || 123); }`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "type:Root.test", Code: tc.code}})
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
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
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
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{name: "no arguments is valid", code: `|| { .s.split(); }`},
		{name: "positive limit only is valid", code: `|| { .s.split(1); }`},
		{name: "negative limit only is valid", code: `|| { .s.split(-1); }`},
		{name: "str separator only is valid", code: `|| { .s.split(','); }`},
		{name: "str separator with limit is valid", code: `|| { .s.split(',', 2); }`},
		{name: "str separator with negative limit is valid", code: `|| { .s.split(',', -1); }`},
		{name: "int limit followed by second argument is rejected", code: `|| { .s.split(1, 2); }`, wantCode: CodeTypeMismatch, wantMsg: "'split' cannot take a second argument when the first argument is a limit (int)"},
		{name: "negative int limit followed by second argument is rejected", code: `|| { .s.split(-1, 2); }`, wantCode: CodeTypeMismatch, wantMsg: "'split' cannot take a second argument when the first argument is a limit (int)"},
		{name: "custom type split method is untouched", code: `|| { .custom.split(1, 2); }`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "type:Root.test", Code: tc.code}})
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
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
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
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{name: "datetime.move years", code: `|| { .dt.move('years', 1); }`},
		{name: "datetime.move months", code: `|| { .dt.move('months', 2); }`},
		{name: "datetime.move weeks", code: `|| { .dt.move('weeks', -1); }`},
		{name: "timeval.move days", code: `|| { .tv.move('days', 3); }`},
		{name: "timeval.move hours", code: `|| { .tv.move('hours', 4); }`},
		{name: "task.again_in minutes", code: `|| { .tk.again_in('minutes', 5); }`},
		{name: "task.again_in seconds", code: `|| { .tk.again_in('seconds', 10); }`},
		{name: "datetime.move dynamic unit is valid", code: `|| { .dt.move(.unit, 1); }`},
		{name: "timeval.move dynamic unit is valid", code: `|| { .tv.move(.unit, 1); }`},
		{name: "task.again_in dynamic unit is valid", code: `|| { .tk.again_in(.unit, 1); }`},
		{name: "datetime.move singular unit is rejected", code: `|| { .dt.move('day', 1); }`, wantCode: CodeTypeMismatch, wantMsg: "'move' argument 1 (unit): expected ('years' | 'months' | 'weeks' | 'days' | 'hours' | 'minutes' | 'seconds'), got 'day'"},
		{name: "timeval.move uppercase unit is rejected", code: `|| { .tv.move('Days', 1); }`, wantCode: CodeTypeMismatch, wantMsg: "'move' argument 1 (unit): expected ('years' | 'months' | 'weeks' | 'days' | 'hours' | 'minutes' | 'seconds'), got 'Days'"},
		{name: "task.again_in unknown unit is rejected", code: `|| { .tk.again_in('millis', 500); }`, wantCode: CodeTypeMismatch, wantMsg: "'again_in' argument 1 (unit): expected ('years' | 'months' | 'weeks' | 'days' | 'hours' | 'minutes' | 'seconds'), got 'millis'"}, {name: "custom type move method is untouched", code: `|| { .custom.move('left', 1); }`},
		{name: "custom type again_in method is untouched", code: `|| { .custom.again_in('later', 1); }`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "type:Root.test", Code: tc.code}})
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
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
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
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{name: "datetime.replace all valid fields", code: `|| { .dt.replace({year: 2026, month: 12, day: 22, hour: 10, minute: 30, second: 0}); }`},
		{name: "timeval.replace subset of valid fields", code: `|| { .tv.replace({minute: 0, second: 0}); }`},
		{name: "datetime.replace empty thing is valid", code: `|| { .dt.replace({}); }`},
		{name: "datetime.replace dynamic variable is valid", code: `|| { .dt.replace(.opts); }`},
		{name: "timeval.replace dynamic variable is valid", code: `|| { .tv.replace(.opts); }`},
		{name: "datetime.replace typo field is rejected", code: `|| { .dt.replace({minute: 0, seond: 0}); }`, wantCode: CodeUnknownProperty, wantMsg: "'replace' unknown property 'seond' on datetime"},
		{name: "timeval.replace unsupported field is rejected", code: `|| { .tv.replace({year: 2025, msec: 0}); }`, wantCode: CodeUnknownProperty, wantMsg: "'replace' unknown property 'msec' on timeval"},
		{name: "custom type replace method is untouched", code: `|| { .custom.replace({seond: 0}); }`},
		{name: "datetime.replace non-int field value is rejected", code: `|| { .dt.replace({minute: '0'}); }`, wantCode: CodeTypeMismatch, wantMsg: "'replace' property 'minute' on datetime: expected int, got str"},
		{name: "timeval.replace bool field value is rejected", code: `|| { .tv.replace({year: true}); }`, wantCode: CodeTypeMismatch, wantMsg: "'replace' property 'year' on timeval: expected int, got bool"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "type:Root.test", Code: tc.code}})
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
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {Fields: map[string]string{"r": "room"}},
	}

	tests := []struct {
		name     string
		code     string
		vars     map[string]any
		wantCode string
		wantMsg  string
	}{
		{name: "NO_IDS constant is known int in room.emit", code: `|| { .r.emit(1, NO_IDS, 'ev'); }`},
		{name: "MATH_PI constant is known float in arithmetic", code: `|| { MATH_PI * 2; }`},
		{name: "MATH_PI constant rejected in int-only position", code: `|| { .r.emit(1, MATH_PI, 'ev'); }`, wantCode: CodeTypeMismatch, wantMsg: "'emit' argument 2 (event_or_flags): expected (str | int), got float"},
		{name: "src.Vars overrides built-in constant", code: `|| { .r.emit(1, NO_IDS, 'ev'); }`, vars: map[string]any{"NO_IDS": "my_event"}},
		{name: "unknown constant still reports unknown-var", code: `|| { DOES_NOT_EXIST; }`, wantCode: CodeUnknownVar, wantMsg: "variable `DOES_NOT_EXIST` is undefined"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "type:Root.test", Code: tc.code, Vars: tc.vars}})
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
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {Fields: map[string]string{"tk": "task"}},
	}

	diags := CheckAll(ifaces, []schema.Source{
		{Name: "type:Root.test", Code: `|| { c = .tk.closure(); c(); }`},
	})
	if len(diags) != 0 {
		t.Fatalf("expected no diagnostics, got %+v", diags)
	}
}

func TestCheckAll_ThingSearchRules(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {
			Fields: map[string]string{
				"t":      "thing",
				"u":      "User",
				"needle": "thing",
				"opts":   "thing",
				"custom": "CustomSearchable",
			},
		},
		"User": {Fields: map[string]string{"name": "str"}},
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
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		// Omitted and valid options
		{name: "thing.search omitted options is valid", code: `|| { .t.search(.needle); }`},
		{name: "thing.search empty options is valid", code: `|| { .t.search(.needle, {}); }`},
		{name: "thing.search partial options (deep only) is valid", code: `|| { .t.search(.needle, {deep: 5}); }`},
		{name: "thing.search partial options (limit only) is valid", code: `|| { .t.search(.needle, {limit: 10}); }`},
		{name: "thing.search both options is valid", code: `|| { .t.search(.needle, {deep: 5, limit: 10}); }`},
		{name: "thing.search dynamic options variable is skipped", code: `|| { .t.search(.needle, .opts); }`},

		// Custom type without its own search method (inherits typed.search)
		{name: "User.search valid partial options", code: `|| { .u.search(.needle, {deep: 5}); }`},
		{name: "User.search unknown option key is rejected", code: `|| { .u.search(.needle, {depth: 5}); }`, wantCode: CodeUnknownProperty, wantMsg: "'search' unknown option 'depth'"},
		{name: "User.search non-int limit value is rejected", code: `|| { .u.search(.needle, {limit: '10'}); }`, wantCode: CodeTypeMismatch, wantMsg: "'search' option 'limit'"},

		// Unknown option keys
		{name: "thing.search unknown option key is rejected", code: `|| { .t.search(.needle, {depth: 5}); }`, wantCode: CodeUnknownProperty, wantMsg: "'search' unknown option 'depth' on thing"},

		// Non-int option values
		{name: "thing.search non-int deep value is rejected", code: `|| { .t.search(.needle, {deep: '5'}); }`, wantCode: CodeTypeMismatch, wantMsg: "'search' option 'deep' on thing: expected int, got str"},
		{name: "thing.search bool limit value is rejected", code: `|| { .t.search(.needle, {limit: true}); }`, wantCode: CodeTypeMismatch, wantMsg: "'search' option 'limit' on thing: expected int, got bool"},

		// Built-in typed.search wins over custom type search method
		{name: "built-in typed.search wins over custom type search method", code: `|| { .custom.search(.needle, {depth: 'any'}); }`, wantCode: CodeUnknownProperty, wantMsg: "'search' unknown option 'depth' on CustomSearchable"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "type:Root.test", Code: tc.code}})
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

func TestCheckAll_TaskAndFutClosureArity(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {
			Fields: map[string]string{
				"dt":   "datetime",
				"args": "list",
				"cb":   "closure",
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		// --- task(id) ---
		{
			name: "task by id is valid",
			code: `|| { task(42); }`,
		},
		{
			name:     "task by id rejects extra argument",
			code:     `|| { task(42, || nil); }`,
			wantCode: CodeWrongArity,
			wantMsg:  "'task' with an id (int) takes only 1 argument",
		},

		// --- task(start, closure, [args]) ---
		{
			name:     "task with start datetime only is rejected",
			code:     `|| { task(.dt); }`,
			wantCode: CodeWrongArity,
			wantMsg:  "'task' with a start time (datetime) requires a closure argument",
		},
		{
			name: "task with 0-arg closure and no args is valid",
			code: `|| { task(.dt, || nil); }`,
		},
		{
			name: "task with 0-arg closure and empty args list is valid",
			code: `|| { task(.dt, || nil, []); }`,
		},
		{
			name: "task with 1-arg closure (task only) and no args is valid",
			code: `|| { task(.dt, |t| t.again_in('days', 1)); }`,
		},
		{
			name: "task with 2-arg closure (task + 1 arg) and 1-elem list is valid",
			code: `|| { task(.dt, |t, x| x, [42]); }`,
		},
		{
			name: "task with 3-arg closure and nested list elem counts top-level elements",
			code: `|| { task(.dt, |t, x, y| x, [1, [2, 3]]); }`,
		},
		{
			name: "task with dynamic args variable is skipped",
			code: `|| { task(.dt, |t, x| x, .args); }`,
		},
		{
			name: "task with closure variable is skipped",
			code: `|| { task(.dt, .cb, [42]); }`,
		},
		{
			name:     "task missing implicit task param with 1-elem list is rejected",
			code:     `|| { task(.dt, |x| x, [42]); }`,
			wantCode: CodeClosureArityMismatch,
			wantMsg:  "'task' closure expects 2 parameter(s) (1 for 'task' + 1 arg(s)), got 1",
		},
		{
			name:     "task with 0-arg closure and non-empty args list is rejected",
			code:     `|| { task(.dt, || nil, [42]); }`,
			wantCode: CodeClosureArityMismatch,
			wantMsg:  "'task' closure expects 2 parameter(s) (1 for 'task' + 1 arg(s)), got 0",
		},
		{
			name:     "task with too many closure params is rejected",
			code:     `|| { task(.dt, |t, x, y| x, [42]); }`,
			wantCode: CodeClosureArityMismatch,
			wantMsg:  "'task' closure expects 2 parameter(s) (1 for 'task' + 1 arg(s)), got 3",
		},

		// --- fut(callback, [args]) ---
		{
			name: "fut with 0-arg closure and no args is valid",
			code: `|| { fut(|| nil); }`,
		},
		{
			name: "fut with 0-arg closure and empty args list is valid",
			code: `|| { fut(|| nil, []); }`,
		},
		{
			name: "fut with 1-arg closure and 1-elem list is valid",
			code: `|| { fut(|x| x, [42]); }`,
		},
		{
			name: "fut with 2-arg closure and nested list elem counts top-level elements",
			code: `|| { fut(|x, y| x, [1, [2, 3]]); }`,
		},
		{
			name: "fut with dynamic args variable is skipped",
			code: `|| { fut(|x| x, .args); }`,
		},
		{
			name: "fut with closure variable is skipped",
			code: `|| { fut(.cb, [42]); }`,
		},
		{
			name:     "fut with mismatched closure arity is rejected",
			code:     `|| { fut(|x, y| x, [42]); }`,
			wantCode: CodeClosureArityMismatch,
			wantMsg:  "'fut' closure expects 1 parameter(s) to match 1 argument(s), got 2",
		},
		{
			name:     "fut with 0-arg closure and non-empty args list is rejected",
			code:     `|| { fut(|| nil, [42]); }`,
			wantCode: CodeClosureArityMismatch,
			wantMsg:  "'fut' closure expects 1 parameter(s) to match 1 argument(s), got 0",
		},

		// --- future(...) deprecated ---
		{
			name:     "future with closure emits deprecated without checking args",
			code:     `|| { future(|| nil); }`,
			wantCode: CodeDeprecated,
			wantMsg:  "'future' is deprecated; use 'fut(callback, [args])' instead",
		},
		{
			name:     "future with nil and extra args emits deprecated without wrong-arity",
			code:     `|| { future(nil, 42, 'ok'); }`,
			wantCode: CodeDeprecated,
			wantMsg:  "'future' is deprecated; use 'fut(callback, [args])' instead",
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

func TestCheckAll_DateTimeAndTimeval(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {
			Fields: map[string]string{
				"ts_f": "float",
				"ts_i": "int",
				"s":    "str",
				"anyv": "any",
			},
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		// --- 0 args ---
		{
			name: "datetime() with no args is valid",
			code: `|| { datetime(); }`,
		},
		{
			name: "timeval() with no args is valid",
			code: `|| { timeval(); }`,
		},

		// --- float overload ---
		{
			name: "datetime(float) is valid",
			code: `|| { datetime(1607609782.5); }`,
		},
		{
			name:     "datetime(float) rejects extra argument",
			code:     `|| { datetime(.ts_f, 'UTC'); }`,
			wantCode: CodeWrongArity,
			wantMsg:  "'datetime' with a float timestamp takes only 1 argument, got 2",
		},

		// --- str overload ---
		{
			name: "datetime(str) is valid",
			code: `|| { datetime('1978-08-07T13:30:00Z'); }`,
		},
		{
			name: "datetime(str, fmt) is valid",
			code: `|| { datetime('2013 37', '%Y %j'); }`,
		},
		{
			name: "timeval(str, fmt) is valid",
			code: `|| { timeval('2013 37', '%Y %j'); }`,
		},
		{
			name:     "datetime(str) rejects more than 2 arguments",
			code:     `|| { datetime('2020-09-14', '%Y-%m-%d', 'UTC'); }`,
			wantCode: CodeWrongArity,
			wantMsg:  "'datetime' with a string takes 1 or 2 arguments (str, [fmt]), got 3",
		},
		{
			name:     "datetime(str, int) rejects non-str format",
			code:     `|| { datetime('2020-09-14', 42); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'datetime' format argument must be str, got int",
		},

		// --- int / (year, month, day, ...) overload ---
		{
			name: "datetime(int) unix timestamp is valid",
			code: `|| { datetime(1607609782); }`,
		},
		{
			name:     "datetime(int, int) missing day is rejected",
			code:     `|| { datetime(2020, 9); }`,
			wantCode: CodeWrongArity,
			wantMsg:  "'datetime' with year and month requires at least 3 arguments (year, month, day)",
		},
		{
			name: "datetime(y, m, d) is valid",
			code: `|| { datetime(2020, 9, 14); }`,
		},
		{
			name: "datetime(y, m, d, h) is valid",
			code: `|| { datetime(2013, 2, 6, 12); }`,
		},
		{
			name: "datetime(y, m, d, zone) is valid",
			code: `|| { datetime(2013, 2, 6, 'Europe/Amsterdam'); }`,
		},
		{
			name: "datetime(y, m, d, h, zone) is valid",
			code: `|| { datetime(2013, 2, 6, 13, 'Europe/Amsterdam'); }`,
		},
		{
			name: "datetime(y, m, d, h, min, zone) is valid",
			code: `|| { datetime(2013, 2, 6, 13, 30, 'UTC'); }`,
		},
		{
			name: "datetime(y, m, d, h, min, sec, zone) is valid",
			code: `|| { datetime(2013, 2, 6, 13, 30, 45, 'UTC'); }`,
		},
		{
			name: "datetime with dynamic any arg is skipped",
			code: `|| { datetime(2013, 2, 6, .anyv); }`,
		},
		{
			name:     "datetime(y, m, d, zone, h) rejects zone before last arg",
			code:     `|| { datetime(2020, 9, 14, 'UTC', 12); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'datetime' time zone (str) must be the last argument",
		},
		{
			name:     "datetime(y, str, d) rejects non-int month",
			code:     `|| { datetime(2020, '09', 14); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'datetime' argument 2 must be int, got str",
		},
		{
			name:     "datetime(y, m, d, h, min, sec, int) rejects non-str 7th arg",
			code:     `|| { datetime(2020, 9, 14, 12, 30, 45, 99); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'datetime' time zone argument must be str, got int",
		},
		{
			name:     "timeval(y, m, d, zone, h) rejects zone before last arg",
			code:     `|| { timeval(2020, 9, 14, 'UTC', 12); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'timeval' time zone (str) must be the last argument",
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

func TestCheckAll_Dict(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {
			Fields: map[string]string{
				"pairs": "list",
				"anyv":  "any",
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
			name: "dict() with no args is valid",
			code: `|| { dict(); }`,
		},
		{
			name: "dict() with empty list is valid",
			code: `|| { dict([]); }`,
		},
		{
			name: "dict() with uuid keys is valid",
			code: `|| {
				dict([
					[uuid(), "Iris"],
					[uuid(), "Fleur"],
					[uuid(), "Fenna"],
					[uuid(), "Nissa"],
				]);
			}`,
		},
		{
			name: "dict() with str and int keys is valid",
			code: `|| { dict([["a", 1], [2, "b"]]); }`,
		},
		{
			name: "dict() with dynamic list variable is valid",
			code: `|| { dict(.pairs); }`,
		},
		{
			name: "dict() with dynamic any variable is valid",
			code: `|| { dict(.anyv); }`,
		},
		{
			name:     "dict() rejects non-list/tuple argument",
			code:     `|| { dict(42); }`,
			wantCode: CodeTypeMismatch,
		},
		{
			name:     "dict() rejects extra argument",
			code:     `|| { dict([], []); }`,
			wantCode: CodeWrongArity,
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
				if d.Code == tc.wantCode && (tc.wantMsg == "" || strings.Contains(d.Message, tc.wantMsg)) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_EnumInfoMpdataLoad(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {
			Fields: map[string]string{
				"s": "str",
				"i": "int",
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
			name: "valid field access on enum_info().load()",
			code: `|| {
				info = enum_info('Color').load();
				.s = info.name;
				.i = info.enum_id;
				.i = info.created_at;
				.s = info.default;
			}`,
		},
		{
			name: "modified_at is (int | nil)",
			code: `|| {
				info = enum_info('Color').load();
				m = info.modified_at;
				is_nil(m) ? 0 : m;
			}`,
		},
		{
			name: "nested methods and members are accessible",
			code: `|| {
				info = enum_info('Color').load();
				info.members;
				info.methods;
			}`,
		},
		{
			name: "unknown property on enum_info().load() is rejected",
			code: `|| {
				info = enum_info('Color').load();
				info.does_not_exist;
			}`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "does_not_exist",
		},
		{
			name: "type mismatch assigning str field to int",
			code: `|| {
				info = enum_info('Color').load();
				.i = info.name;
			}`,
			wantCode: CodeTypeMismatch,
		},
		{
			name: "enum_info rejects non-str argument",
			code: `|| {
				enum_info(42);
			}`,
			wantCode: CodeTypeMismatch,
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
				if d.Code == tc.wantCode && (tc.wantMsg == "" || strings.Contains(d.Message, tc.wantMsg)) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_EnumsInfoMpdataMapLoad(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {
			Fields: map[string]string{
				"names": "list<str>",
				"ids":   "list<int>",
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
			name: "valid map over enums_info().load().name",
			code: `|| {
				.names = enums_info().map(|mp| mp.load().name);
				.ids = enums_info().map(|mp| mp.load().enum_id);
			}`,
		},
		{
			name: "typo property namee on enums_info().map(|mp| mp.load().namee)",
			code: `|| {
				enums_info().map(|mp| mp.load().namee);
			}`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "namee",
		},
		{
			name: "type mismatch assigning mapped str names to list<int>",
			code: `|| {
				.ids = enums_info().map(|mp| mp.load().name);
			}`,
			wantCode: CodeTypeMismatch,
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
				if d.Code == tc.wantCode && (tc.wantMsg == "" || strings.Contains(d.Message, tc.wantMsg)) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}
func TestCheckAll_ModEnum(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {
			Fields: map[string]string{
				"actionStr": "str",
				"actionAny": "any",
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
			name: "valid add, mod, def, del, ren",
			code: `|| {
				mod_enum('Color', 'add', 'RED', 1);
				mod_enum('Color', 'mod', 'RED', 2);
				mod_enum('Color', 'def', 'RED');
				mod_enum('Color', 'ren', 'RED', 'CRIMSON');
				mod_enum('Color', 'del', 'CRIMSON');
			}`,
		},
		{
			name: "dynamic action variable is skipped",
			code: `|| {
				a = 'def';
				mod_enum('Color', a, 'RED');
			}`,
		},
		{
			name: "str and any action variables are accepted",
			code: `|| {
				mod_enum('Color', .actionStr, 'RED');
				mod_enum('Color', .actionAny, 'RED');
			}`,
		},
		{
			name:     "invalid action literal rejected by JSON union",
			code:     `|| { mod_enum('Color', 'foo', 'RED'); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'mod_enum' argument 2 (action): expected ('add' | 'def' | 'del' | 'mod' | 'ren'), got 'foo'",
		},
		{
			name:     "add missing value",
			code:     `|| { mod_enum('Color', 'add', 'RED'); }`,
			wantCode: CodeWrongArity,
			wantMsg:  "expects 4 arguments",
		},
		{
			name:     "def with extra value",
			code:     `|| { mod_enum('Color', 'def', 'RED', 1); }`,
			wantCode: CodeWrongArity,
			wantMsg:  "expects 3 arguments",
		},
		{
			name:     "ren with non-str target",
			code:     `|| { mod_enum('Color', 'ren', 'RED', 123); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "expected str, got int",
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
				if d.Code == tc.wantCode && (tc.wantMsg == "" || strings.Contains(d.Message, tc.wantMsg)) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_IntLiteralUnion(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {
			Fields: map[string]string{
				"n": "int",
				"a": "any",
				"s": "str",
			},
		},
	}
	ifaces.Procedures = map[string]*schema.Callable{
		"set_mode": {
			Params: []schema.Param{
				{Name: "mode", Type: "(-1 | 0 | 1 | 0b10 | 0o10 | 0x10)"},
			},
			Returns: "nil",
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "valid int literals",
			code: `|| {
				set_mode(-1);
				set_mode(0);
				set_mode(1);
				set_mode(0b10);
				set_mode(0o10);
				set_mode(0x10);
			}`,
		},
		{
			name: "dynamic int and any variables are accepted",
			code: `|| {
				set_mode(.n);
				set_mode(.a);
			}`,
		},
		{
			name:     "invalid int literal is rejected",
			code:     `|| { set_mode(2); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'set_mode' argument 1 (mode): expected (-1 | 0 | 1 | 0b10 | 0o10 | 0x10), got 2",
		},
		{
			name:     "non-int variable is rejected",
			code:     `|| { set_mode(.s); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'set_mode' argument 1 (mode): expected (-1 | 0 | 1 | 0b10 | 0o10 | 0x10), got str",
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
				if d.Code == tc.wantCode && (tc.wantMsg == "" || strings.Contains(d.Message, tc.wantMsg)) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_ModType(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {
			Fields: map[string]string{
				"actionStr": "str",
				"actionAny": "any",
			},
		},
		"User": {
			Fields: map[string]string{
				"name":  "str",
				"age":   "int",
				"group": "(Group | nil)",
				"tags":  "set<Tag>",
				"bad":   "Group",
			},
			Methods: map[string]*schema.Callable{
				"greet": {},
			},
		},
		"Group": {
			Fields: map[string]string{
				"users": "set<User>",
			},
		},
		"Tag": {
			Fields: map[string]string{
				"owners": "set<User>",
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
			name: "valid actions",
			code: `|| {
				mod_type('User', 'add', 'email', 'str');
				mod_type('User', 'add', 'score', 'int', 0);
				mod_type('User', 'add', 'label', |u| u.name);
				mod_type('User', 'all', |u| { u.age += 1; });
				mod_type('User', 'del', 'age');
				mod_type('User', 'hid', true);
				mod_type('User', 'idx', false);
				mod_type('User', 'mod', 'name', 'str?');
				mod_type('User', 'mod', 'name', 'str', |u| u.name);
				mod_type('User', 'nro', 'name', |u| { u.name = 'x'; });
				mod_type('User', 'rel', 'group', 'users');
				mod_type('User', 'rel', 'tags', 'owners');
				mod_type('User', 'ren', 'name', 'full_name');
				mod_type('User', 'row', ['name', 'age', 'greet']);
				mod_type('User', 'row', nil);
				mod_type('User', 'wpo', true);
			}`,
		},
		{
			name: "dynamic str and any action variables are accepted",
			code: `|| {
				mod_type('User', .actionStr, 'name');
				mod_type('User', .actionAny, 'name');
			}`,
		},
		{
			name:     "invalid action literal rejected by JSON union",
			code:     `|| { mod_type('User', 'foo', 'name'); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'mod_type' argument 2 (action): expected ('add' | 'all' | 'del' | 'hid' | 'idx' | 'mod' | 'nro' | 'rel' | 'ren' | 'row' | 'wpo'), got 'foo'",
		},
		{
			name:     "add missing definition",
			code:     `|| { mod_type('User', 'add', 'name'); }`,
			wantCode: CodeWrongArity,
			wantMsg:  "expects 4 to 5 arguments",
		},
		{
			name:     "add invalid definition type",
			code:     `|| { mod_type('User', 'add', 'name', 123); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "expected (str | closure), got int",
		},
		{
			name:     "all with non-closure callback",
			code:     `|| { mod_type('User', 'all', 'nope'); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "expected closure, got str",
		},
		{
			name:     "del with extra arg",
			code:     `|| { mod_type('User', 'del', 'name', 'extra'); }`,
			wantCode: CodeWrongArity,
			wantMsg:  "expects 3 arguments",
		},
		{
			name:     "hid with non-bool mode",
			code:     `|| { mod_type('User', 'hid', 'yes'); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "expected bool, got str",
		},
		{
			name:     "idx with non-bool mode",
			code:     `|| { mod_type('User', 'idx', 'yes'); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "expected bool, got str",
		},
		{
			name:     "wpo with non-bool mode",
			code:     `|| { mod_type('User', 'wpo', 'yes'); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "expected bool, got str",
		},
		{
			name:     "mod with non-closure callback",
			code:     `|| { mod_type('User', 'mod', 'name', 'str?', 123); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "expected closure, got int",
		},
		{
			name:     "nro missing callback",
			code:     `|| { mod_type('User', 'nro', 'name'); }`,
			wantCode: CodeWrongArity,
			wantMsg:  "expects 4 arguments",
		},
		{
			name:     "nro with non-closure callback",
			code:     `|| { mod_type('User', 'nro', 'name', 'nope'); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "expected closure, got str",
		},
		{
			name:     "ren with non-str target",
			code:     `|| { mod_type('User', 'ren', 'name', 123); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "expected str, got int",
		},
		{
			name:     "rel unknown field on source type",
			code:     `|| { mod_type('User', 'rel', 'missing', 'users'); }`,
			wantCode: CodeModTypeSchema,
			wantMsg:  "'mod_type' action 'rel': unknown field 'missing' on type 'User'",
		},
		{
			name:     "rel non-nullable non-set field rejected",
			code:     `|| { mod_type('User', 'rel', 'bad', 'users'); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'mod_type' action 'rel': field 'bad' on type 'User' must be set<T> or (T | nil), got Group",
		},
		{
			name:     "rel unknown target field on target type",
			code:     `|| { mod_type('User', 'rel', 'group', 'missing'); }`,
			wantCode: CodeModTypeSchema,
			wantMsg:  "'mod_type' action 'rel': unknown target field 'missing' on type 'Group'",
		},
		{
			name:     "row with unknown column",
			code:     `|| { mod_type('User', 'row', ['name', 'missing']); }`,
			wantCode: CodeModTypeSchema,
			wantMsg:  "'mod_type' action 'row': unknown field or method 'missing' on type 'User'",
		},
		{
			name:     "row with invalid columns type",
			code:     `|| { mod_type('User', 'row', 'name'); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "expected (list<str> | tuple<str> | nil), got str",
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
				if d.Code == tc.wantCode && (tc.wantMsg == "" || strings.Contains(d.Message, tc.wantMsg)) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_New(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {
			Fields: map[string]string{
				"tp": "str",
			},
		},
		"T": {
			Fields: map[string]string{
				"name": "str",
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
			name: "dynamic type name is allowed",
			code: `|| {
				new(.tp);
				new(.tp, {name: 'iris'});
			}`,
		},
		{
			name:     "new with string literal only suggests T{}",
			code:     `|| { new('T'); }`,
			wantCode: CodePreferDirectSyntax,
			wantMsg:  "avoid 'new(\"T\", ...)' with a string literal; use 'T{}' instead",
		},
		{
			name:     "new with string literal and init suggests T{...}",
			code:     `|| { new('T', {name: 'iris'}); }`,
			wantCode: CodePreferDirectSyntax,
			wantMsg:  "avoid 'new(\"T\", ...)' with a string literal; use 'T{...}' instead",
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
				if d.Code == tc.wantCode && (tc.wantMsg == "" || strings.Contains(d.Message, tc.wantMsg)) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_NewType(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {
			Fields: map[string]string{
				"tp": "str",
			},
		},
	}

	tooLong := strings.Repeat("A", 256)

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "valid type names and optional flags",
			code: `|| {
				new_type('User');
				new_type('_Internal2');
				new_type('Item', 1);
				new_type(.tp);
			}`,
		},
		{
			name:     "lowercase start is rejected",
			code:     `|| { new_type('user'); }`,
			wantCode: CodeInvalidName,
			wantMsg:  `'new_type' invalid type name "user": cannot start with a lowercase letter`,
		},
		{
			name:     "digit start is rejected",
			code:     `|| { new_type('1User'); }`,
			wantCode: CodeInvalidName,
			wantMsg:  `'new_type' invalid type name "1User": must start with A-Z or '_' and contain only A-Z, a-z, 0-9, or '_'`,
		},
		{
			name:     "invalid character is rejected",
			code:     `|| { new_type('User-Name'); }`,
			wantCode: CodeInvalidName,
			wantMsg:  `'new_type' invalid type name "User-Name": must start with A-Z or '_' and contain only A-Z, a-z, 0-9, or '_'`,
		},
		{
			name:     "name longer than 255 characters is rejected",
			code:     `|| { new_type('` + tooLong + `'); }`,
			wantCode: CodeInvalidName,
			wantMsg:  "must be at most 255 characters",
		},
		{
			name:     "non-int flags is rejected",
			code:     `|| { new_type('User', 'WPO'); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'new_type' argument 2 (flags): expected int, got str",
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
				if d.Code == tc.wantCode && (tc.wantMsg == "" || strings.Contains(d.Message, tc.wantMsg)) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_Regex(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {
			Fields: map[string]string{
				"pat": "str",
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
			name: "valid direct regex and dynamic regex() call",
			code: `|| {
				/^[a-z0-9_]+$/;
				regex(.pat);
			}`,
		},
		{
			name: "valid PCRE2 lookahead and backreference do not false-positive",
			code: `|| {
				/(?=.*\d)[a-zA-Z0-9]{8,}/;
				/(\w+)\s+\1/;
				/[a-z]++/;
			}`,
		},
		{
			name:     "regex() with string literal suggests direct syntax",
			code:     `|| { regex('^foo'); }`,
			wantCode: CodePreferDirectSyntax,
			wantMsg:  `avoid 'regex("^foo")' with a string literal; use '/^foo/' instead`,
		},
		{
			name:     "invalid direct regex literal is caught",
			code:     `|| { /[unclosed/; }`,
			wantCode: CodeInvalidRegex,
			wantMsg:  "invalid regex pattern /[unclosed/:",
		},
		{
			name:     "invalid pattern inside regex() literal is caught",
			code:     `|| { regex('(unclosed'); }`,
			wantCode: CodeInvalidRegex,
			wantMsg:  `invalid regex pattern "(unclosed":`,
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
				if d.Code == tc.wantCode && (tc.wantMsg == "" || strings.Contains(d.Message, tc.wantMsg)) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_Root(t *testing.T) {
	tests := []struct {
		name     string
		scope    string
		root     *schema.Root
		types    map[string]*schema.TypeDef
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name:  "collection scope with typed root allows known field",
			scope: "@collection:stuff",
			root:  &schema.Root{Kind: "type", Name: "Root"},
			types: map[string]*schema.TypeDef{
				"Root": {
					Fields: map[string]string{
						"name": "str",
					},
				},
			},
			code: `|| { root().name; }`,
		},
		{
			name:  "collection scope with typed root catches unknown field",
			scope: "@collection:stuff",
			root:  &schema.Root{Kind: "type", Name: "Root"},
			types: map[string]*schema.TypeDef{
				"Root": {
					Fields: map[string]string{
						"name": "str",
					},
				},
			},
			code:     `|| { root().missing; }`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "unknown property 'missing' on type 'Root'",
		},
		{
			name:  "collection scope with plain thing root returns thing",
			scope: "@collection:stuff",
			root:  &schema.Root{Kind: "thing"},
			code:  `|| { root(); }`,
		},
		{
			name:     "thingsdb scope returns nil",
			scope:    "@thingsdb",
			root:     &schema.Root{Kind: "type", Name: "Root"},
			types:    map[string]*schema.TypeDef{"Root": {Fields: map[string]string{"name": "str"}}},
			code:     `|| { root().name; }`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "cannot access property 'name' on nil",
		},
		{
			name:     "node scope returns nil",
			scope:    "@node",
			root:     &schema.Root{Kind: "type", Name: "Root"},
			types:    map[string]*schema.TypeDef{"Root": {Fields: map[string]string{"name": "str"}}},
			code:     `|| { root().name; }`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "cannot access property 'name' on nil",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			ifaces.Scope = tc.scope
			ifaces.Root = tc.root
			ifaces.Types = tc.types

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
				if d.Code == tc.wantCode && (tc.wantMsg == "" || strings.Contains(d.Message, tc.wantMsg)) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_SetEnum(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{Kind: "type", Name: "Root"}
	ifaces.Types = map[string]*schema.TypeDef{
		"Root": {
			Fields: map[string]string{
				"members": "thing",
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
			name: "valid uniform int enum",
			code: `|| {
				set_enum('E', {
					red: 0,
					blue: 1,
					green: 2,
				});
			}`,
		},
		{
			name: "valid uniform str enum",
			code: `|| {
				set_enum('E', {
					red: '#f00',
					blue: '#00f',
				});
			}`,
		},
		{
			name: "dynamic thing variable is accepted",
			code: `|| {
				set_enum('E', .members);
			}`,
		},
		{
			name: "mixed int and str members is rejected",
			code: `|| {
				set_enum('E', {
					red: 0,
					blue: 1,
					green: '#00f',
				});
			}`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'set_enum' members must all have the same type: 'green' is str, expected int (matching 'blue')",
		},
		{
			name:     "non-thing members argument is rejected",
			code:     `|| { set_enum('E', [0, 1]); }`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "'set_enum' argument 2 (members):",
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
				if d.Code == tc.wantCode && (tc.wantMsg == "" || strings.Contains(d.Message, tc.wantMsg)) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_TaskWSE(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Scope = "@collection:stuff"
	ifaces.Procedures = map[string]*schema.Callable{
		"mutate": {
			Returns: "nil",
			WSE:     true,
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name:     "task with 1 arg does not trigger WSE",
			code:     `|| { task(123); mutate(); }`,
			wantCode: CodeWSEMissingBang,
			wantMsg:  "mutate",
		},
		{
			name: "task with 2 args triggers WSE",
			code: `|| { task(datetime(), || {}); mutate(); }`,
		},
		{
			name: "task with 3 args triggers WSE",
			code: `|| { task(datetime(), || {}, []); mutate(); }`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "procedure:test", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && (tc.wantMsg == "" || strings.Contains(d.Message, tc.wantMsg)) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_TryReturnType(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Scope = "@collection:stuff"
	ifaces.Procedures = map[string]*schema.Callable{
		"make_err": {
			Returns: "error",
			WSE:     false,
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "try with str literal matches (error | str)",
			code: `|| -> (error | str) { try('ok'); }`,
		},
		{
			name: "try with str literal matches reversed (str | error)",
			code: `|| -> (str | error) { try('ok'); }`,
		},
		{
			name:     "try with str literal does not match plain str",
			code:     `|| -> (str) { try('ok'); }`,
			wantCode: CodeReturnTypeMismatch,
			wantMsg:  "got (error | str)",
		},
		{
			name: "try with error-returning call returns error without duplication",
			code: `|| -> (error) { try(make_err()); }`,
		},
		{
			name: "try with unknown expression returns any",
			code: `|x| -> (str) { try(x); }`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "procedure:test", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && (tc.wantMsg == "" || strings.Contains(d.Message, tc.wantMsg)) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_TypeGuard(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Scope = "@collection:stuff"
	ifaces.Types = map[string]*schema.TypeDef{
		"User": {
			Fields: map[string]string{
				"name": "str",
			},
		},
		"Admin": {
			Fields: map[string]string{
				"role": "str",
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
			name: "type(obj) == 'User' narrows to User in then branch",
			code: `|obj: (User | Admin)| -> (str) {
				if (type(obj) == 'User') { obj.name; } else { obj.role; }
			}`,
		},
		{
			name: "type(obj) != 'User' narrows to Admin in then branch and User in else branch",
			code: `|obj: (User | Admin)| -> (str) {
				if (type(obj) != 'User') { obj.role; } else { obj.name; }
			}`,
		},
		{
			name: "'User' == type(obj) narrows to User in then branch",
			code: `|obj: (User | Admin)| -> (str) {
				if ('User' == type(obj)) { obj.name; } else { obj.role; }
			}`,
		},
		{
			name: "'User' != type(obj) narrows to Admin in then branch and User in else branch",
			code: `|obj: (User | Admin)| -> (str) {
				if ('User' != type(obj)) { obj.role; } else { obj.name; }
			}`,
		},
		{
			name: "type(obj) == 'User' rejects Admin-only property in then branch",
			code: `|obj: (User | Admin)| -> (str) {
				if (type(obj) == 'User') { obj.role; } else { ''; }
			}`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "role",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "procedure:test", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && (tc.wantMsg == "" || strings.Contains(d.Message, tc.wantMsg)) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_TypeAll(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Scope = "@collection:stuff"
	ifaces.Types = map[string]*schema.TypeDef{
		"User": {
			Fields: map[string]string{
				"name": "str",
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
			name: "type_all with string literal matches set<User>",
			code: `|| -> (set<User>) { type_all('User'); }`,
		},
		{
			name:     "type_all with string literal rejects wrong set element type",
			code:     `|| -> (set<str>) { type_all('User'); }`,
			wantCode: CodeReturnTypeMismatch,
			wantMsg:  "got set<User>",
		},
		{
			name: "type_all with non-literal falls back to set<typed>",
			code: `|name: str| -> (set<typed>) { type_all(name); }`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "procedure:test", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && (tc.wantMsg == "" || strings.Contains(d.Message, tc.wantMsg)) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_TypeAssert(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Scope = "@collection:stuff"
	ifaces.Types = map[string]*schema.TypeDef{
		"User": {
			Fields: map[string]string{
				"name": "str",
			},
		},
		"Admin": {
			Fields: map[string]string{
				"role": "str",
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
			name: "type_assert with str literal narrows to User",
			code: `|obj: (User | Admin)| -> (str) {
				type_assert(obj, 'User');
				obj.name;
			}`,
		},
		{
			name: "type_assert with str literal rejects other union member property",
			code: `|obj: (User | Admin)| -> (str) {
				type_assert(obj, 'User');
				obj.role;
			}`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "role",
		},
		{
			name: "type_assert with str literal and custom error message",
			code: `|obj: (User | Admin)| -> (str) {
				type_assert(obj, 'User', 'expected a User');
				obj.name;
			}`,
		},
		{
			name: "type_assert with list<str> narrows to union",
			code: `|x: any| -> (int | float) {
				type_assert(x, ['int', 'float']);
				x;
			}`,
		},
		{
			name: "type_assert with non-literal second arg does not narrow",
			code: `|obj: (User | Admin), allowed: str| -> (User | Admin) {
				type_assert(obj, allowed);
				obj;
			}`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "procedure:test", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && (tc.wantMsg == "" || strings.Contains(d.Message, tc.wantMsg)) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_RootThing(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Scope = "@collection:stuff"
	ifaces.Root = &schema.Root{
		Kind: "thing",
		Keys: map[string]string{
			"name": "str",
			"test": "closure",
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "access known property on root thing",
			code: `|| -> (str) { .name; }`,
		},
		{
			name:     "reject unknown property on root thing",
			code:     `|| -> (str) { .missing; }`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "missing",
		},
		{
			name: "call built-in thing method .id() on root thing",
			code: `|| { .id(); }`,
		},
		{
			name: "call built-in thing method .to_type() on root thing",
			code: `|| { .to_type('App'); }`,
		},
		{
			name: "call custom closure property .test() on root thing",
			code: `|| { .test(); }`,
		},
		{
			name:     "reject unknown method on root thing",
			code:     `|| { .nonexistent(); }`,
			wantCode: CodeUnknownMethod,
			wantMsg:  "nonexistent",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "procedure:test", Code: tc.code},
			})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && (tc.wantMsg == "" || strings.Contains(d.Message, tc.wantMsg)) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s containing %q, got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_PrescanForwardDeclaration(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Scope = "@collection:stuff"

	code := `
new_procedure('new_order', || -> (Order) {
	Order{};
});

new_type('Order');
`
	diags := CheckAll(ifaces, []schema.Source{
		{Name: "setup.ti", Code: code},
	})
	if len(diags) != 0 {
		t.Fatalf("expected no diagnostics, got %+v", diags)
	}

	// Ensure caller's ifaces was not mutated.
	if ifaces.Types != nil {
		if _, leaked := ifaces.Types["Order"]; leaked {
			t.Fatalf("expected shadow clone to isolate 'Order' from original ifaces")
		}
	}
	if ifaces.Procedures != nil {
		if _, leaked := ifaces.Procedures["new_order"]; leaked {
			t.Fatalf("expected shadow clone to isolate 'new_order' from original ifaces")
		}
	}
}

func TestCheckAll_PrescanSetAndDelType(t *testing.T) {
	t.Run("set_type adds fields for forward reference", func(t *testing.T) {
		ifaces := testInterfaces()
		ifaces.Scope = "@collection:stuff"

		code := `
new_procedure('new_order', || -> (Order) {
	Order{total: 10.5, note: 'urgent'};
});

new_type('Order');
set_type('Order', {
	total: 'float',
	note: 'str?',
});
`
		diags := CheckAll(ifaces, []schema.Source{
			{Name: "setup.ti", Code: code},
		})
		if len(diags) != 0 {
			t.Fatalf("expected no diagnostics, got %+v", diags)
		}
	})

	t.Run("del_type removes type from shadow ifaces", func(t *testing.T) {
		ifaces := testInterfaces()
		ifaces.Scope = "@collection:stuff"

		code := `
del_type('Order');
Order{};
`
		diags := CheckAll(ifaces, []schema.Source{
			{Name: "setup.ti", Code: code},
		})
		found := false
		for _, d := range diags {
			if d.Code == CodeUnknownType {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected %s after del_type, got %+v", CodeUnknownType, diags)
		}
	})
}

func TestCheckAll_PrescanNewProcedureSignature(t *testing.T) {
	t.Run("resolves typed params and union return type", func(t *testing.T) {
		ifaces := testInterfaces()
		ifaces.Scope = "@collection:stuff"

		code := `
new_type('Order');
set_type('Order', {
	total: 'float',
});

new_procedure('create_order', |meta: {tag: str, count: int}, items: list<str>| -> (Order | nil) {
	Order{total: 10.5};
});

// Valid call matching the parsed signature
create_order({tag: 'web', count: 2}, ['a', 'b']);
`
		diags := CheckAll(ifaces, []schema.Source{
			{Name: "setup.ti", Code: code},
		})
		if len(diags) != 0 {
			t.Fatalf("expected no diagnostics, got %+v", diags)
		}
	})

	t.Run("flags wrong arity and argument type from prescanned signature", func(t *testing.T) {
		ifaces := testInterfaces()
		ifaces.Scope = "@collection:stuff"

		code := `
new_procedure('add_nums', |a: int, b: int| -> (int) {
	a + b;
});

add_nums(1);
add_nums(1, 'two');
`
		diags := CheckAll(ifaces, []schema.Source{
			{Name: "setup.ti", Code: code},
		})

		var hasArity, hasType bool
		for _, d := range diags {
			if d.Code == CodeWrongArity {
				hasArity = true
			}
			if d.Code == CodeTypeMismatch {
				hasType = true
			}
		}
		if !hasArity {
			t.Fatalf("expected %s for wrong arg count, got %+v", CodeWrongArity, diags)
		}
		if !hasType {
			t.Fatalf("expected %s for wrong arg type, got %+v", CodeTypeMismatch, diags)
		}
	})
}

func TestCheckAll_PrescanRootToTypeInNestedProcedure(t *testing.T) {
	t.Run("nested procedure sees promoted root type and preserves to_type check", func(t *testing.T) {
		ifaces := testInterfaces()
		ifaces.Scope = "@collection:stuff"

		code := `
new_type('App');
set_type('App', {
	version: 'int',
	get_version: || -> (int) .version,
});

new_procedure('get_version', || -> (int) {
	.version;
});

.to_type('App');

`
		diags := CheckAll(ifaces, []schema.Source{
			{Name: "setup.ti", Code: code},
		})
		if len(diags) != 0 {
			t.Fatalf("expected no diagnostics, got %+v", diags)
		}

		// Ensure original Root was not mutated.
		if ifaces.Root != nil && ifaces.Root.Name == "App" {
			t.Fatalf("expected shadow clone to isolate Root change from original ifaces")
		}
	})

	t.Run("already-typed root still flags to_type on root", func(t *testing.T) {
		ifaces := testInterfaces()
		ifaces.Scope = "@collection:stuff"
		ifaces.Root = &schema.Root{
			Kind: "type",
			Name: "App",
			Type: "App",
		}
		ifaces.Types["App"] = &schema.TypeDef{
			Kind:    "type",
			Name:    "App",
			Fields:  map[string]string{"version": "int"},
			Methods: make(map[string]*schema.Callable),
		}

		code := `
new_procedure('reset_root', || -> (nil) {
	.to_type('App');
});
`
		diags := CheckAll(ifaces, []schema.Source{
			{Name: "proc.ti", Code: code},
		})
		found := false
		for _, d := range diags {
			if d.Code == CodeUnknownMethod {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected %s when root is already typed, got %+v", CodeUnknownMethod, diags)
		}
	})
}

func TestCheckAll_DirectiveStubModules(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Scope = "@collection:stuff"

	code := `
// tilint:modules requests, mysql

requests.get('https://example.com');
mysql.query('SELECT 1', 123);
`
	diags := CheckAll(ifaces, []schema.Source{
		{Name: "script.ti", Code: code},
	})
	if len(diags) != 0 {
		t.Fatalf("expected no diagnostics for stubbed modules, got %+v", diags)
	}
}

func TestCheckAll_DirectiveDisable(t *testing.T) {
	t.Run("disables listed rules while keeping others", func(t *testing.T) {
		ifaces := testInterfaces()
		ifaces.Scope = "@collection:stuff"

		code := `
// tilint:disable unknown-var

missing_var;
new_procedure('add_nums', |a: int, b: int| -> (int) {
	a + b;
});
add_nums(1);
`
		diags := CheckAll(ifaces, []schema.Source{
			{Name: "script.ti", Code: code},
		})

		var hasUnknownVar, hasArity bool
		for _, d := range diags {
			if d.Code == CodeUnknownVar {
				hasUnknownVar = true
			}
			if d.Code == CodeWrongArity {
				hasArity = true
			}
		}
		if hasUnknownVar {
			t.Fatalf("expected %s to be suppressed, got %+v", CodeUnknownVar, diags)
		}
		if !hasArity {
			t.Fatalf("expected %s to remain active, got %+v", CodeWrongArity, diags)
		}
	})

	t.Run("disable all suppresses every diagnostic in the file", func(t *testing.T) {
		ifaces := testInterfaces()
		ifaces.Scope = "@collection:stuff"

		code := `
// tilint:disable all

missing_var;
also_missing.foo();
`
		diags := CheckAll(ifaces, []schema.Source{
			{Name: "script.ti", Code: code},
		})
		if len(diags) != 0 {
			t.Fatalf("expected no diagnostics with disable all, got %+v", diags)
		}
	})
}

func TestCheckAll_InterfacesUnknownOption(t *testing.T) {
	t.Run("flags unknown option in interfaces()", func(t *testing.T) {
		ifaces := testInterfaces()
		ifaces.Scope = "@collection:stuff"

		code := `
interfaces({built: true});
`
		diags := CheckAll(ifaces, []schema.Source{
			{Name: "script.ti", Code: code},
		})

		var hasUnknownProp bool
		for _, d := range diags {
			if d.Code == CodeUnknownProperty {
				hasUnknownProp = true
			}
		}
		if !hasUnknownProp {
			t.Fatalf("expected %s for unknown option 'built', got %+v", CodeUnknownProperty, diags)
		}
	})

	t.Run("allows valid options in interfaces()", func(t *testing.T) {
		ifaces := testInterfaces()
		ifaces.Scope = "@collection:stuff"

		code := `
interfaces({include_builtins: true, include_root: false});
`
		diags := CheckAll(ifaces, []schema.Source{
			{Name: "script.ti", Code: code},
		})

		if len(diags) != 0 {
			t.Fatalf("expected no diagnostics for valid options, got %+v", diags)
		}
	})
}

func TestCheckAll_BlockAndClosureScoping(t *testing.T) {
	t.Run("block variable leaks to outer scope", func(t *testing.T) {
		ifaces := testInterfaces()
		ifaces.Scope = "@collection:stuff"

		code := `
{
	x = 4;
};
x;
`
		diags := CheckAll(ifaces, []schema.Source{
			{Name: "script.ti", Code: code},
		})

		if len(diags) != 0 {
			t.Fatalf("expected no diagnostics for variable defined in block, got %+v", diags)
		}
	})

	t.Run("closure variable stays local", func(t *testing.T) {
		ifaces := testInterfaces()
		ifaces.Scope = "@collection:stuff"

		code := `
range(2).each(|| y = 2);
y;
`
		diags := CheckAll(ifaces, []schema.Source{
			{Name: "script.ti", Code: code},
		})

		var hasUndefinedVar bool
		for _, d := range diags {
			if strings.Contains(d.Message, "variable `y` is undefined") {
				hasUndefinedVar = true
			}
		}
		if !hasUndefinedVar {
			t.Fatalf("expected undefined variable diagnostic for 'y', got %+v", diags)
		}
	})
}

func TestNormalizeSetTypeField(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		// Empty / whitespace
		{name: "empty", in: "", want: ""},
		{name: "whitespace only", in: "   ", want: ""},
		{name: "flags only", in: "&+-^*?!", want: ""},

		// Numeric & bool
		{name: "id / hash", in: "#", want: "int"},
		{name: "int", in: "int", want: "int"},
		{name: "int range", in: "int<0:10>", want: "int"},
		{name: "uint", in: "uint", want: "int"},
		{name: "pint", in: "pint", want: "int"},
		{name: "nint", in: "nint", want: "int"},
		{name: "float", in: "float", want: "float"},
		{name: "float range", in: "float<0.0:1.0>", want: "float"},
		{name: "number", in: "number", want: "(int | float)"},
		{name: "bool", in: "bool", want: "bool"},
		{name: "bool constraint", in: "bool<true>", want: "bool"},

		// Strings & bytes
		{name: "str", in: "str", want: "str"},
		{name: "str range", in: "str<1:50>", want: "str"},
		{name: "utf8", in: "utf8", want: "str"},
		{name: "utf8 range", in: "utf8<0:10>", want: "str"},
		{name: "email", in: "email", want: "str"},
		{name: "email constraint", in: "email<..>", want: "str"},
		{name: "tel", in: "tel", want: "str"},
		{name: "tel constraint", in: "tel<..>", want: "str"},
		{name: "url", in: "url", want: "str"},
		{name: "url constraint", in: "url<..>", want: "str"},
		{name: "regex pattern", in: "/^[a-z]+$/", want: "str"},
		{name: "bytes", in: "bytes", want: "bytes"},
		{name: "raw", in: "raw", want: "(str | bytes)"},

		// Built-in types
		{name: "any", in: "any", want: "any"},
		{name: "closure", in: "closure", want: "closure"},
		{name: "datetime", in: "datetime", want: "datetime"},
		{name: "enum", in: "enum", want: "enum"},
		{name: "error", in: "error", want: "error"},
		{name: "regex", in: "regex", want: "regex"},
		{name: "room", in: "room", want: "room"},
		{name: "task", in: "task", want: "task"},
		{name: "template", in: "template", want: "template"},
		{name: "timeval", in: "timeval", want: "timeval"},
		{name: "uuid", in: "uuid", want: "uuid"},
		{name: "nil", in: "nil", want: "nil"},

		// Thing, custom types, enums
		{name: "plain thing", in: "thing", want: "(thing | typed)"},
		{name: "typed thing", in: "thing<MyType>", want: "thing<MyType>"},
		{name: "custom type", in: "MyType", want: "MyType"},
		{name: "custom enum with member", in: "Status{OK}", want: "Status"},

		// Containers
		{name: "empty list", in: "[]", want: "list"},
		{name: "list of pint", in: "[pint]", want: "list<int>"},
		{name: "list of optional pint", in: "[pint?]", want: "list<(int | nil)>"},
		{name: "empty set", in: "{}", want: "set"},
		{name: "set of utf8 range", in: "{utf8<0:10>}", want: "set<str>"},
		{name: "plain dict", in: "dict", want: "dict"},
		{name: "typed dict", in: "dict<str:pint>", want: "dict<str:int>"},
		{name: "nested dict with optional list", in: "dict<str:[pint?]?>", want: "dict<str:(list<(int | nil)> | nil)>"},

		// Prefix flags & optionality
		{name: "prefix flags stripped", in: "&^MyType", want: "MyType"},
		{name: "all prefix flags stripped", in: "&+-^*?!pint", want: "int"},
		{name: "optional pint", in: "pint?", want: "(int | nil)"},
		{name: "optional any stays any", in: "any?", want: "any"},
		{name: "optional nil stays nil", in: "nil?", want: "nil"},
		{name: "optional regex pattern", in: "/^[a-z]+$/?", want: "(str | nil)"},
		{name: "optional list of optional pint", in: "[pint?]?", want: "(list<(int | nil)> | nil)"},
		{name: "flags and optional combined", in: "&^Status{OK}?", want: "(Status | nil)"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := normalizeSetTypeField(tc.in)
			if got != tc.want {
				t.Fatalf("normalizeSetTypeField(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestParseSetEnumMembers(t *testing.T) {
	tests := []struct {
		name        string
		src         string
		wantType    string
		wantDefault string
		wantMembers []string
		wantMethods []string
	}{
		{
			name:        "string enum with method",
			src:         `{ NL: '+31 123', WA: '+31 456', as_str: |this| -> (str) this.value() }`,
			wantType:    "str",
			wantDefault: "NL",
			wantMembers: []string{"NL", "WA"},
			wantMethods: []string{"as_str"},
		},
		{
			name:        "method before first member does not set type or default",
			src:         `{ as_str: || 'hi', FIRST: 1, SECOND: 2 }`,
			wantType:    "int",
			wantDefault: "FIRST",
			wantMembers: []string{"FIRST", "SECOND"},
			wantMethods: []string{"as_str"},
		},
		{
			name:        "float enum",
			src:         `{ LOW: 0.5, HIGH: 1.5 }`,
			wantType:    "float",
			wantDefault: "LOW",
			wantMembers: []string{"LOW", "HIGH"},
		},
		{
			name:        "thing enum with nested fields and method",
			src:         `{ A: { x: 1, y: 2 }, B: { x: 3, y: 4 }, sum: |this| this.value().x + this.value().y }`,
			wantType:    "thing",
			wantDefault: "A",
			wantMembers: []string{"A", "B"},
			wantMethods: []string{"sum"},
		},
		{
			name:        "empty enum has no members",
			src:         `{}`,
			wantType:    "",
			wantDefault: "",
		},
		{
			name:        "methods only enum has no members",
			src:         `{ foo: |this| this.name(), bar: || 42 }`,
			wantType:    "",
			wantDefault: "",
			wantMethods: []string{"foo", "bar"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			toks, err := lexer.Tokenize(tc.src)
			if err != nil {
				t.Fatalf("lexer.Tokenize(%q) failed: %v", tc.src, err)
			}
			braceIdx := 0
			for i, tok := range toks {
				if tok.Kind == lexer.LBrace {
					braceIdx = i
					break
				}
			}

			ed := &schema.EnumDef{
				Kind:    "enum",
				Name:    "TestEnum",
				Members: make(map[string]any),
				Methods: make(map[string]*schema.Callable),
			}
			parseSetEnumMembers(toks, braceIdx, ed)

			if ed.Type != tc.wantType {
				t.Errorf("Type = %q, want %q", ed.Type, tc.wantType)
			}
			if ed.Default != tc.wantDefault {
				t.Errorf("Default = %q, want %q", ed.Default, tc.wantDefault)
			}
			if len(ed.Members) != len(tc.wantMembers) {
				t.Errorf("len(Members) = %d (%v), want %d (%v)", len(ed.Members), ed.Members, len(tc.wantMembers), tc.wantMembers)
			}
			for _, m := range tc.wantMembers {
				if _, ok := ed.Members[m]; !ok {
					t.Errorf("missing expected member %q in %v", m, ed.Members)
				}
			}
			if len(ed.Methods) != len(tc.wantMethods) {
				t.Errorf("len(Methods) = %d (%v), want %d (%v)", len(ed.Methods), ed.Methods, len(tc.wantMethods), tc.wantMethods)
			}
			for _, fn := range tc.wantMethods {
				if _, ok := ed.Methods[fn]; !ok {
					t.Errorf("missing expected method %q in %v", fn, ed.Methods)
				}
			}
		})
	}
}

func TestEnumDynamicLookup(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		wantCode string
	}{
		{
			name: "dynamic lookup with str var",
			code: `
set_enum('Number', {
    NL: '+31 12345678',
    WA: '+31 87654321',
});
k = 'NL';
Number{||k};
`,
			wantCode: "",
		},
		{
			name: "dynamic lookup with str literal",
			code: `
set_enum('Number', {
    NL: '+31 12345678',
});
Number{||'NL'};
`,
			wantCode: "",
		},
		{
			name: "dynamic lookup with any var",
			code: `
set_enum('Number', {
    NL: '+31 12345678',
});
f = |x| {
    Number{||x};
};
`,
			wantCode: "",
		},
		{
			name: "dynamic lookup returning int fails",
			code: `
set_enum('Number', {
    NL: '+31 12345678',
});
Number{||123};
`,
			wantCode: CodeTypeMismatch,
		},
		{
			name: "dynamic lookup returning int var fails",
			code: `
set_enum('Number', {
    NL: '+31 12345678',
});
k = 42;
Number{||k};
`,
			wantCode: CodeTypeMismatch,
		},
		{
			name: "empty enum braces still fails",
			code: `
set_enum('Number', {
    NL: '+31 12345678',
});
Number{};
`,
			wantCode: CodeEmptyEnum,
		},
		{
			name: "static valid member still passes",
			code: `
set_enum('Number', {
    NL: '+31 12345678',
});
Number{NL};
`,
			wantCode: "",
		},
		{
			name: "static unknown member still fails",
			code: `
set_enum('Number', {
    NL: '+31 12345678',
});
Number{BAD};
`,
			wantCode: CodeUnknownEnumMember,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			ifaces.Scope = "@collection:test"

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
				if d.Code == tc.wantCode {
					return
				}
			}
			t.Fatalf("expected diagnostic code %q, got %+v", tc.wantCode, diags)
		})
	}
}

func TestSetTypeClosureFieldCallable(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		wantCode string
	}{
		{
			name: "closure field called with no args",
			code: `
set_type('T', {
    c: 'closure',
});
T{}.c();
`,
			wantCode: "",
		},
		{
			name: "closure field called with arbitrary args",
			code: `
set_type('T', {
    c: 'closure',
});
T{}.c(1, 'hello', true);
`,
			wantCode: "",
		},
		{
			name: "closure field return type is any (allows chaining)",
			code: `
set_type('T', {
    c: 'closure',
});
res = T{}.c();
res.anything();
`,
			wantCode: "",
		},
		{
			name: "unknown method on type with closure field still fails",
			code: `
set_type('T', {
    c: 'closure',
});
T{}.nope();
`,
			wantCode: CodeUnknownMethod,
		},
		{
			name: "non-closure field is not callable",
			code: `
set_type('T', {
    s: 'str',
});
T{}.s();
`,
			wantCode: CodeUnknownMethod,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			ifaces.Scope = "@collection:test"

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
				if d.Code == tc.wantCode {
					return
				}
			}
			t.Fatalf("expected diagnostic code %q, got %+v", tc.wantCode, diags)
		})
	}
}

func TestCheckBinOp_LogicalAndEquality(t *testing.T) {
	tests := []struct {
		op       string
		left     string
		right    string
		wantType string
		wantOK   bool
	}{
		// Equality always returns bool
		{op: "==", left: "int", right: "str", wantType: "bool", wantOK: true},
		{op: "!=", left: "int", right: "int", wantType: "bool", wantOK: true},
		{op: "==", left: "any", right: "nil", wantType: "bool", wantOK: true},

		// Short-circuiting || returns deciding operand
		{op: "||", left: "int", right: "str", wantType: "(int | str)", wantOK: true},
		{op: "||", left: "int", right: "int", wantType: "int", wantOK: true},
		{op: "||", left: "str", right: "nil", wantType: "(str | nil)", wantOK: true},
		{op: "||", left: "any", right: "str", wantType: "any", wantOK: true},
		{op: "||", left: "int", right: "", wantType: "any", wantOK: true},

		// Short-circuiting && returns deciding operand
		{op: "&&", left: "int", right: "str", wantType: "(int | str)", wantOK: true},
		{op: "&&", left: "bool", right: "bool", wantType: "bool", wantOK: true},
		{op: "&&", left: "int", right: "any", wantType: "any", wantOK: true},
		{op: "&&", left: "", right: "str", wantType: "any", wantOK: true},
	}

	for _, tc := range tests {
		name := tc.left + " " + tc.op + " " + tc.right
		t.Run(name, func(t *testing.T) {
			got, ok := parser.CheckBinOp(tc.op, tc.left, tc.right)
			if ok != tc.wantOK {
				t.Fatalf("CheckBinOp(%q, %q, %q) ok = %v, want %v", tc.op, tc.left, tc.right, ok, tc.wantOK)
			}
			if got != tc.wantType {
				t.Fatalf("CheckBinOp(%q, %q, %q) = %q, want %q", tc.op, tc.left, tc.right, got, tc.wantType)
			}
		})
	}
}

func TestCheckAll_SetTypeClosureMethods(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "closure literal field can be called as method",
			code: `
set_type('Request', {
	user_id: 'int',
	fun: |r| nil,
});

Request{}.fun();
`,
		},
		{
			name: "zero-arg closure literal field can be called",
			code: `
set_type('Request', {
	ping: || 'pong',
});

Request{}.ping();
`,
		},
		{
			name: "typed closure literal with return hint accepts matching arg",
			code: `
set_type('Request', {
	calc: |this, a: str| -> (int) { 1 },
});

Request{}.calc('hello');
`,
		},
		{
			name: "typed closure literal rejects wrong argument type",
			code: `
set_type('Request', {
	calc: |this, a: str| -> (int) { 1 },
});

Request{}.calc(123);
`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "str",
		},
		{
			name: "unknown method on type with closure literal still fails",
			code: `
set_type('Request', {
	fun: |r| nil,
});

Request{}.nope();
`,
			wantCode: CodeUnknownMethod,
			wantMsg:  "unknown method 'nope' on type 'Request'",
		},
		{
			name: "non-closure field is still not callable",
			code: `
set_type('Request', {
	user_id: 'int',
});

Request{}.user_id();
`,
			wantCode: CodeUnknownMethod,
			wantMsg:  "unknown method 'user_id' on type 'Request'",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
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

func TestCheckAll_SetEnumTemplateStringClosure(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "enum closure with template string followed by value member",
			code: `
set_enum('Status', {
	fmt: |s| ` + "`<{123}>`" + `,
	OK: 1,
	ERR: 2,
});
`,
		},
		{
			name: "enum closure with template string followed by another method",
			code: `
set_enum('Status', {
	fmt: |s| ` + "`<{123}>`" + `,
	test: |s| nil,
	OK: 1,
});
`,
		},
		{
			name: "enum value type mismatch after template string closure still caught",
			code: `
set_enum('Status', {
	fmt: |s| ` + "`<{123}>`" + `,
	OK: 1,
	BAD: 'nope',
});
`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "must all have the same type",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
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

func TestCheckAll_ThingGenericGet(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "thing<A>.get() resolves value type for chained assign",
			code: `
set_type('A', {name: 'str'});
set_type('B', {
	x: 'thing<A>',
});

B{}.x.get('a').assign({
	name: 'iris',
});
`,
		},
		{
			name: "thing<A>.get() rejects unknown method on A",
			code: `
set_type('A', {name: 'str'});
set_type('B', {
	x: 'thing<A>',
});

B{}.x.get('a').nope();
`,
			wantCode: CodeUnknownMethod,
			wantMsg:  "unknown method 'nope' on type '(A | any)'",
		},
		{
			name: "thing<A>.get() allows calling custom method defined on A",
			code: `
set_type('A', {
	name: 'str',
	greet: |this| this.name,
});
set_type('B', {
	x: 'thing<A>',
});

B{}.x.get('a').greet();
`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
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

func TestCheckAll_NormalRootThingAssign(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Root = &schema.Root{
		Kind: "thing",
		Keys: map[string]string{
			"count": "int",
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "assign new property on normal root thing is allowed",
			code: `.t = 5;`,
		},
		{
			name:     "read unknown property on normal root thing is rejected",
			code:     `.t;`,
			wantCode: CodeUnknownProperty,
			wantMsg:  "unknown property 't' on root thing",
		},
		{
			name:     "assign wrong type to known property on normal root thing is rejected",
			code:     `.count = 'nope';`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "cannot assign str to property 'count' (expected int) on root thing",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			ifaces.Root = &schema.Root{
				Kind: "thing",
				Keys: map[string]string{
					"count": "int",
				},
			}
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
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

func TestCheckAll_ClosureCalls(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "call untyped closure parameter inside new_procedure",
			code: `
new_procedure('t', |cb| {
	cb(1);
});
`,
		},
		{
			name: "recursive closure variable",
			code: `
x = |a| a < 10 ? x(a+1) : a;
x(5);
`,
		},
		{
			name:     "genuinely unknown function is still rejected",
			code:     `nope(1);`,
			wantCode: CodeUnknownFunction,
			wantMsg:  "unknown function 'nope'",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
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

func TestCheckAll_CustomTypeCompat(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "custom type matches (thing | typed) in set.has",
			code: `
t = set();
set_type('T', {name: 'str'});
t.has(T{});
`,
		},
		{
			name: "non-thing type is still rejected in set.has",
			code: `
t = set();
t.has(42);
`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "expected (thing | typed), got int",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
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

func TestCheckAll_DynamicThingAndTypedMethods(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "thing(2) allows arbitrary method on (thing | typed)",
			code: `
t = thing(2);
t.test();
`,
		},
		{
			name: "pure (any) allows arbitrary method",
			code: `
set_type('T', {
	x: || {
		wse();
	},
});
T{}.x().some();
`,
		},
		{
			name: "built-in typed method id() works on custom type",
			code: `
set_type('T', {name: 'str'});
T{}.id();
`,
		},
		{
			name: "unknown method on known custom type union (A | any) is still caught",
			code: `
set_type('A', {name: 'str'});
set_type('B', {x: 'thing<A>'});
B{}.x.get('a').nope();
`,
			wantCode: CodeUnknownMethod,
			wantMsg:  "unknown method 'nope' on type '(A | any)'",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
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

func TestCheckAll_UntypedListPush(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "untyped list allows push with any type",
			code: `
a = [];
a.push(1);
`,
		},
		{
			name: "typed list still rejects mismatched push",
			code: `
set_type('T', {items: '[str]'});
T{}.items.push(1);
`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "expected str, got int",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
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

func TestCheckAll_AnonymousTypeLiteral(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "map_wrap accepts anonymous type literal",
			code: `
arr = [{}];
arr.map_wrap(&{
	id: '#',
	push_tokens: '[str]',
});
`,
		},
		{
			name: "map_wrap rejects plain thing literal",
			code: `
arr = [{}];
arr.map_wrap({
	id: '#',
});
`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "expected (str | anonymous), got",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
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

func TestCheckAll_ThingIDStorageNarrowing(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "fresh thing literal id is nil (cannot assign to int)",
			code: `
t = {};
id = t.id();
n = id + 1;
`,
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `nil` and `int`",
		},
		{
			name: "thing loaded by id has int id",
			code: `
t = thing(123);
id = t.id();
n = id + 1;
`,
		},
		{
			name: "fresh thing becomes stored after assigning to root property",
			code: `
t = {};
.x = t;
id = t.id();
n = id + 1;
`,
		},
		{
			name: "fresh typed instance id is nil before storing",
			code: `
c = Container{};
id = c.id();
n = id + 1;
`,
			wantCode: CodeInvalidBinOp,
			wantMsg:  "`+` not supported between `nil` and `int`",
		},
		{
			name: "typed instance loaded by id has int id",
			code: `
c = Container(42);
id = c.id();
n = id + 1;
`,
		},
		{
			name: "unknown parameter keeps (nil | int) id",
			code: `
need_int = |n: int| n;
fn = |t: thing| {
	return need_int(t.id());
};
`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "nil",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			ifaces.Types["Container"] = &schema.TypeDef{
				Kind:   "type",
				Fields: map[string]string{"name": "str"},
			}
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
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

func TestCheckAll_ShortCircuitGuardNarrowing(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		wantCode string
	}{
		{
			name: "is_nil(a) || a.x when a is nil (unreachable RHS)",
			code: `
a = nil;
is_nil(a) || a.x;
`,
		},
		{
			name: "is_nil(a) || a.x when a is (nil | User)",
			code: `
fn = |a: (nil | User)| {
	return is_nil(a) || a.name;
};
`,
		},
		{
			name: "!is_nil(a) && a.x when a is (nil | User)",
			code: `
fn = |a: (nil | User)| {
	return !is_nil(a) && a.name;
};
`,
		},
		{
			name: "is_nil(a) || a.x restores type after expression",
			code: `
a = nil;
is_nil(a) || a.x;
a.y;
`,
			wantCode: CodeUnknownProperty,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			ifaces.Types["User"] = &schema.TypeDef{
				Kind:   "type",
				Fields: map[string]string{"name": "str"},
			}
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode {
					return
				}
			}
			t.Fatalf("expected diagnostic %s, got %+v", tc.wantCode, diags)
		})
	}
}

func TestCheckAll_GuardedIfBranchVars(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		wantCode string
	}{
		{
			name: "variable assigned in both guarded if/else branches stays visible",
			code: `
r = nil;
if (is_nil(r)) {
	prev = 5;
} else {
	prev = 6;
};
n = prev + 1;
`,
		},
		{
			name: "variable assigned in single guarded if branch stays visible",
			code: `
r = nil;
if (is_nil(r)) {
	prev = 5;
};
n = prev + 1;
`,
		},
		{
			name: "guarded var keeps its narrowed type inside branch",
			code: `
fn = |r: (nil | int)| {
	if (!is_nil(r)) {
		return r + 1;
	};
	return 0;
};
`,
		},
		{
			name: "guarded var reassigned inside if branch keeps new type",
			code: `
r = nil;
if (is_nil(r)) {
	r = 5;
};
n = r + 1;
`,
		},
		{
			name: "guarded var reassigned inside else branch keeps new type",
			code: `
r = nil;
if (!is_nil(r)) {
	n = 1;
} else {
	r = 5;
};
n = r + 1;
`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode {
					return
				}
			}
			t.Fatalf("expected diagnostic %s, got %+v", tc.wantCode, diags)
		})
	}
}

func TestCheckAll_ListOfCustomTypeCompatibility(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		wantCode string
	}{
		{
			name: "set accepts list of custom type",
			code: `
set_type('T', {name: 'str'});
arr = [T{}];
set(arr);
`,
		},
		{
			name: "set rejects list of non-thing type",
			code: `
arr = [1, 2, 3];
set(arr);
`,
			wantCode: CodeTypeMismatch,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode {
					return
				}
			}
			t.Fatalf("expected diagnostic %s, got %+v", tc.wantCode, diags)
		})
	}
}

func TestCheckAll_TypeInstFieldTypesAndAssertNarrowing(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "type instantiation rejects wrong field value type",
			code: `
set_type('P', {name: 'str'});
P{name: 1};
`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "cannot assign int to property 'name' (expected str) on type 'P'",
		},
		{
			name: "type instantiation accepts matching field value type",
			code: `
set_type('P', {name: 'str'});
P{name: 'ok'};
`,
		},
		{
			name: "type instantiation shorthand field rejects wrong type",
			code: `
set_type('P', {name: 'str'});
name = 1;
P{name:};
`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "cannot assign int to property 'name' (expected str) on type 'P'",
		},
		{
			name: "assert(is_str(z)) narrows union to str",
			code: `
set_type('P', {name: 'str'});
d = datetime();
z = d.zone();
assert(is_str(z));
P{}.name = z;
`,
		},
		{
			name: "assert(!is_nil(z)) strips nil from union",
			code: `
set_type('P', {name: 'str'});
d = datetime();
z = d.zone();
assert(!is_nil(z));
P{}.name = z;
`,
		},
		{
			name: "assert(!is_str(z)) strips str from union leaving nil",
			code: `
set_type('P', {name: 'str'});
d = datetime();
z = d.zone();
assert(!is_str(z));
P{}.name = z;
`,
			wantCode: CodeTypeMismatch,
			wantMsg:  "cannot assign nil to property 'name' (expected str) on type 'P'",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode && (tc.wantMsg == "" || strings.Contains(d.Message, tc.wantMsg)) {
					return
				}
			}
			t.Fatalf("expected diagnostic %s (%q), got %+v", tc.wantCode, tc.wantMsg, diags)
		})
	}
}

func TestCheckAll_AssertNotNilDottedPathInMap(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Types["T"] = &schema.TypeDef{
		Name: "T",
		Fields: map[string]string{
			"x": "(thing | nil)",
		},
	}

	tests := []struct {
		name string
		code string
	}{
		{
			name: "temp variable narrowed with assert",
			code: `
arr = [T{}];
set(arr.map(|t| {
	x = t.x;
	assert(!is_nil(x));
	x;
}));
`,
		},
		{
			name: "dotted path narrowed with assert",
			code: `
arr = [T{}];
set(arr.map(|t| {
	assert(!is_nil(t.x));
	t.x;
}));
`,
		},
		{
			name: "dotted path narrowed with assert and message",
			code: `
arr = [T{}];
set(arr.map(|t| {
	assert(!is_nil(t.x), 'x must not be nil');
	t.x;
}));
`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
			if len(diags) != 0 {
				t.Fatalf("expected no diagnostics, got %+v", diags)
			}
		})
	}
}

func TestCheckAll_TypeAssertDottedPath(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Types["User"] = &schema.TypeDef{
		Name: "User",
		Fields: map[string]string{
			"name": "str",
		},
	}
	ifaces.Types["T"] = &schema.TypeDef{
		Name: "T",
		Fields: map[string]string{
			"x": "(User | nil)",
			"n": "(int | float | nil)",
		},
	}

	tests := []struct {
		name     string
		code     string
		wantCode string
	}{
		{
			name: "single type narrows dotted path",
			code: `
t = T{};
type_assert(t.x, 'User');
name = t.x.name;
`,
		},
		{
			name: "single type with message narrows dotted path",
			code: `
t = T{};
type_assert(t.x, 'User', 'expected User');
name = t.x.name;
`,
		},
		{
			name: "list union narrows dotted path",
			code: `
t = T{};
type_assert(t.n, ['int', 'float']);
v = t.n + 1;
`,
		},
		{
			name:     "without type_assert nullable property is rejected",
			code:     "t = T{}; set(t.x);",
			wantCode: CodeTypeMismatch,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
			if tc.wantCode == "" {
				if len(diags) != 0 {
					t.Fatalf("expected no diagnostics, got %+v", diags)
				}
				return
			}
			for _, d := range diags {
				if d.Code == tc.wantCode {
					return
				}
			}
			t.Fatalf("expected diagnostic %s, got %+v", tc.wantCode, diags)
		})
	}
}

func TestPeekTypeAssert_ViaCheckAll(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Types["User"] = &schema.TypeDef{
		Name:   "User",
		Fields: map[string]string{"name": "str"},
	}
	ifaces.Types["T"] = &schema.TypeDef{
		Name:   "T",
		Fields: map[string]string{"x": "(User | nil)"},
	}

	diags := CheckAll(ifaces, []schema.Source{{
		Name: "test.ti",
		Code: "t = T{}; type_assert(t.x, 'User'); name = t.x.name;",
	}})
	if len(diags) != 0 {
		t.Fatalf("expected no diagnostics, got %+v", diags)
	}
}

func TestCheckAll_AssertIsNilDoesNotLeakIntoClosureParam(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Types["Parent"] = &schema.TypeDef{
		Name:   "Parent",
		Fields: map[string]string{"id": "int"},
	}
	ifaces.Types["Condition"] = &schema.TypeDef{
		Name:   "Condition",
		Fields: map[string]string{"parent": "Parent"},
	}
	ifaces.Types["Asset"] = &schema.TypeDef{
		Name:   "Asset",
		Fields: map[string]string{"disabled_conditions": "set<Condition>"},
	}
	ifaces.Types["Container"] = &schema.TypeDef{
		Name: "Container",
		Fields: map[string]string{
			"disabled_conditions": "set<Condition>",
			"assets":              "list<Asset>",
		},
	}

	tests := []struct {
		name string
		code string
	}{
		{
			name: "closure param c shadows outer assert(is_nil(c))",
			code: `
fn = |this, from, target| {
	c = this.disabled_conditions.find(|c| from.parent._isin(c.parent) && !target._isin(c.parent));
	assert(is_nil(c), 'already used');
	this.assets.each(|a| {
		c = a.disabled_conditions.find(|c| from.parent._isin(c.parent) && !target._isin(c.parent));
	});
};
`,
		},
		{
			name: "nested find with uninferred receiver still does not inherit nil",
			code: `
fn = |this, from, target, items| {
	c = this.disabled_conditions.find(|c| from.parent._isin(c.parent));
	assert(is_nil(c), 'already used');
	items.find(|c| c.parent.id > 0);
};
`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "bla.ti", Code: tc.code}})
			for _, d := range diags {
				if d.Code == CodeUnknownProperty {
					t.Fatalf("unexpected %s diagnostic: %+v", d.Code, d)
				}
			}
		})
	}
}

func TestCheckAll_InlineThingGetMethod(t *testing.T) {
	ifaces := testInterfaces()

	tests := []struct {
		name string
		code string
	}{
		{
			name: "inline thing literal allows get on missing key",
			code: `
m = {
    a: 1,
};

x = m.get('b');
`,
		},
		{
			name: "inline thing literal allows get on existing key",
			code: `
m = {a: 1};
x = m.get('a');
`,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{{Name: "bla.ti", Code: tc.code}})
			for _, d := range diags {
				if d.Code == CodeUnknownMethod {
					t.Fatalf("unexpected %s diagnostic: %+v", d.Code, d)
				}
			}
		})
	}
}

func TestCheckAll_LiveTypeMethodRootProperty(t *testing.T) {
	baseInterfaces := func(root *schema.Root) *schema.Interfaces {
		ifaces := testInterfaces()
		ifaces.Root = root
		ifaces.Types = map[string]*schema.TypeDef{
			"Root": {
				Name:   "Root",
				Fields: map[string]string{"name": "str"},
			},
			"Item": {
				Name:   "Item",
				Fields: map[string]string{"title": "str"},
				Methods: map[string]*schema.Callable{
					"read_root_name": {
						Kind:    "method",
						Name:    "read_root_name",
						Owner:   "Item",
						Returns: "str",
						Params:  []schema.Param{{Name: "this", Type: "Item"}},
					},
					"read_unknown_root_prop": {
						Kind:    "method",
						Name:    "read_unknown_root_prop",
						Owner:   "Item",
						Returns: "str",
						Params:  []schema.Param{{Name: "this", Type: "Item"}},
					},
				},
			},
		}
		ifaces.Enums = map[string]*schema.EnumDef{
			"Status": {
				Name: "Status",
				Methods: map[string]*schema.Callable{
					"read_root_name": {
						Kind:    "method",
						Name:    "read_root_name",
						Owner:   "Status",
						Returns: "str",
						Params:  []schema.Param{{Name: "m", Type: "Status"}},
					},
					"read_unknown_root_prop": {
						Kind:    "method",
						Name:    "read_unknown_root_prop",
						Owner:   "Status",
						Returns: "str",
						Params:  []schema.Param{{Name: "m", Type: "Status"}},
					},
				},
			},
		}
		return ifaces
	}

	type testCase struct {
		name     string
		root     *schema.Root
		src      schema.Source
		wantCode string
		wantMsg  string
	}

	typedRoot := &schema.Root{Kind: "type", Name: "Root"}
	untypedRoot := &schema.Root{Kind: "thing", Keys: map[string]string{"other": "int"}}

	tests := []testCase{
		{
			name: "type method accesses typed root property .name",
			root: typedRoot,
			src: schema.Source{
				Name: "type:Item.read_root_name",
				Code: `|this| -> (str) { .name; }`,
			},
		},
		{
			name: "enum method accesses typed root property .name",
			root: typedRoot,
			src: schema.Source{
				Name: "enum:Status.read_root_name",
				Code: `|m| -> (str) { .name; }`,
			},
		},
		{
			name:     "type method accesses unknown root property on typed root",
			root:     typedRoot,
			src:      schema.Source{Name: "type:Item.read_unknown_root_prop", Code: `|this| -> (str) { .missing; }`},
			wantCode: CodeUnknownProperty,
			wantMsg:  "missing",
		},
		{
			name:     "enum method accesses unknown root property on typed root",
			root:     typedRoot,
			src:      schema.Source{Name: "enum:Status.read_unknown_root_prop", Code: `|m| -> (str) { .missing; }`},
			wantCode: CodeUnknownProperty,
			wantMsg:  "missing",
		},
		{
			name:     "type method when Root is nil",
			root:     nil,
			src:      schema.Source{Name: "type:Item.read_root_name", Code: `|this| -> (str) { .name; }`},
			wantCode: CodeUnknownProperty,
			wantMsg:  "name",
		},
		{
			name:     "enum method when Root is nil",
			root:     nil,
			src:      schema.Source{Name: "enum:Status.read_root_name", Code: `|m| -> (str) { .name; }`},
			wantCode: CodeUnknownProperty,
			wantMsg:  "name",
		},
		{
			name:     "type method when Root is untyped thing",
			root:     untypedRoot,
			src:      schema.Source{Name: "type:Item.read_root_name", Code: `|this| -> (str) { .name; }`},
			wantCode: CodeUnknownProperty,
			wantMsg:  "name",
		},
		{
			name:     "enum method when Root is untyped thing",
			root:     untypedRoot,
			src:      schema.Source{Name: "enum:Status.read_root_name", Code: `|m| -> (str) { .name; }`},
			wantCode: CodeUnknownProperty,
			wantMsg:  "name",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := baseInterfaces(tc.root)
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

func TestCheckAll_WSEMarkedCallableDoesNotReportMissingBang(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: loadTestBuiltins(),
		Root:     &schema.Root{Kind: "thing"},
		Procedures: map[string]*schema.Callable{
			"save_widget": {
				Name:    "save_widget",
				Returns: "nil",
				WSE:     true,
			},
		},
		Types: map[string]*schema.TypeDef{
			"Widget": {
				Name: "Widget",
				Methods: map[string]*schema.Callable{
					"_set_options": {Name: "_set_options", Returns: "nil", WSE: true},
					"_set_widgets": {Name: "_set_widgets", Returns: "nil", WSE: true},
				},
			},
		},
	}

	sources := []schema.Source{
		{
			Name: "procedure:save_widget",
			Code: `|widget| {
	w = Widget{};
	w._set_options(widget);
}`,
		},
		{
			Name: "type:Widget._set_widgets",
			Code: `|widget| {
	this._set_options(widget);
}`,
		},
	}

	diags := CheckAll(ifaces, sources)
	for _, d := range diags {
		if d.Code == CodeWSEMissingBang || d.Code == CodeWSEInNonWSE {
			t.Fatalf("unexpected WSE diagnostic on WSE-marked callable: %+v", d)
		}
	}
}

func TestCheckAll_RootThingPropNotShadowedByTypeSetProp(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: loadTestBuiltins(),
		Root: &schema.Root{
			Kind: "thing",
			Keys: map[string]string{
				"domains": "thing<Domain>",
			},
		},
		Types: map[string]*schema.TypeDef{
			"Domain": {
				Name: "Domain",
				Methods: map[string]*schema.Callable{
					"del": {Name: "del", Returns: "any", WSE: true},
				},
			},
			"Container": {
				Name: "Container",
				Fields: map[string]string{
					"domains": "set<Domain>",
				},
				Methods: map[string]*schema.Callable{
					"_remove": {Name: "_remove", Returns: "nil", WSE: true},
				},
			},
		},
	}

	src := schema.Source{
		Name: "type:Container._remove",
		Code: `|this| {
	this.domains.each(|d| .domains.del(d.name));
	this.domains.clear();
}`,
	}

	diags := CheckAll(ifaces, []schema.Source{src})
	for _, d := range diags {
		if d.Code == CodeUnknownMethod {
			t.Fatalf("unexpected %s diagnostic on root .domains.del: %+v", CodeUnknownMethod, d)
		}
	}
}

func TestCheckAll_OptionalChainAnyUnionNoUnknownMethod(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: loadTestBuiltins(),
		Root:     &schema.Root{Kind: "thing"},
		Types: map[string]*schema.TypeDef{
			"Widget": {
				Name: "Widget",
				Fields: map[string]string{
					"options": "thing",
				},
			},
			"View": {
				Name: "View",
				Fields: map[string]string{
					"widgets": "list<Widget>",
				},
			},
			"Container": {
				Name: "Container",
				Fields: map[string]string{
					"views": "list<View>",
				},
				Methods: map[string]*schema.Callable{
					"_upd_asset_in_view": {Name: "_upd_asset_in_view", Returns: "nil"},
				},
			},
		},
	}

	src := schema.Source{
		Name: "type:Container._upd_asset_in_view",
		Code: `|this, asset, to| {
	asset_id = asset.id();
	this.views.each(|v| v.widgets.each(|w| {
		if (w.options.get('assets')..has(asset_id)) {
			w.options.container_id = to.id();
		};
	}));
}`,
	}

	diags := CheckAll(ifaces, []schema.Source{src})
	for _, d := range diags {
		if d.Code == CodeUnknownMethod {
			t.Fatalf("unexpected %s diagnostic on optional-chained .has: %+v", CodeUnknownMethod, d)
		}
	}
}

func TestCheckAll_OptionalChainNilPropertyNoUnknownProperty(t *testing.T) {
	ifaces := &schema.Interfaces{
		Builtins: loadTestBuiltins(),
	}

	src := schema.Source{
		Name: "type:C.test",
		Code: `
			a = nil;
			if (a..m == true) {
				42;
			};
		`,
	}
	diags := CheckAll(ifaces, []schema.Source{src})
	for _, d := range diags {
		if d.Code == "unknown-property" {
			t.Fatalf("unexpected unknown-property diagnostic on optional-chained ..m: %+v", d)
		}
	}
}
func TestCheckAll_IsNilPropertyGuardInLogicalChainsNoTypeMismatch(t *testing.T) {
	tests := []struct {
		name             string
		code             string
		wantTypeMismatch bool
	}{
		{
			name: "control: unguarded c.label triggers type-mismatch",
			code: `
|this: Parent| {
	this.parent.enabled_rules
		.filter(|c| this.labels.has(c.label));
}
`,
			wantTypeMismatch: true,
		},
		{
			name: "or guard narrows x.y before method call",
			code: `
|this: Parent| {
	this.parent.enabled_rules
		.filter(|c| (is_nil(c.label) || this.labels.has(c.label)));
}
`,
			wantTypeMismatch: false,
		},
		{
			name: "and guard narrows x.y after negation",
			code: `
|this: Parent| {
	this.parent.enabled_rules
		.filter(|c| (!is_nil(c.label) && this.labels.has(c.label)));
}
`,
			wantTypeMismatch: false,
		},
		{
			name: "compound or/and guards on multiple x.y properties",
			code: `
|this: Parent| {
	this.parent.enabled_rules
		.filter(|c| ((is_nil(c.label) || this.labels.has(c.label)) && (is_nil(c.exclude_label) || !this.labels.has(c.exclude_label))));
}
`,
			wantTypeMismatch: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			ifaces.Types = map[string]*schema.TypeDef{
				"Parent": {
					Fields: map[string]string{
						"parent":        "Parent",
						"enabled_rules": "list<Rule>",
						"labels":        "set<Label>",
					},
				},
				"Rule": {
					Fields: map[string]string{
						"label":         "Label | nil",
						"exclude_label": "Label | nil",
					},
				},
				"Label": {},
			}
			ifaces.Root = &schema.Root{
				Kind: "type",
				Name: "Parent",
			}

			diags := CheckAll(ifaces, []schema.Source{
				{Name: "type:Parent.test", Code: tc.code},
			})

			var gotTypeMismatch bool
			for _, d := range diags {
				if d.Code == CodeTypeMismatch {
					gotTypeMismatch = true
				}
			}
			if tc.wantTypeMismatch && !gotTypeMismatch {
				t.Fatalf("expected %s diagnostic, got none (%+v)", CodeTypeMismatch, diags)
			}
			if !tc.wantTypeMismatch && gotTypeMismatch {
				t.Fatalf("unexpected %s diagnostic: %+v", CodeTypeMismatch, diags)
			}
		})
	}
}

func TestCheckAll_FilterClosureElemTypeMismatchStep1(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Types = map[string]*schema.TypeDef{
		"Parent": {
			Fields: map[string]string{
				"parent":        "Parent",
				"enabled_rules": "list<Rule>",
				"labels":        "set<Label>",
			},
		},
		"Rule": {
			Fields: map[string]string{
				"label":         "Label | nil",
				"exclude_label": "Label | nil",
			},
		},
		"Label": {},
	}
	ifaces.Root = &schema.Root{
		Kind: "type",
		Name: "Parent",
	}

	code := `
|this: Parent| {
	this.parent.enabled_rules
		.filter(|c| this.labels.has(c.label));
}
`
	diags := CheckAll(ifaces, []schema.Source{
		{Name: "type:Parent.test", Code: code},
	})

	var gotTypeMismatch bool
	for _, d := range diags {
		if d.Code == CodeTypeMismatch {
			gotTypeMismatch = true
		}
	}
	if !gotTypeMismatch {
		t.Fatalf("expected %s diagnostic, got none (%+v)", CodeTypeMismatch, diags)
	}
}

func TestCheckAll_FilterClosureElemTypeMismatchStep2(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Types = map[string]*schema.TypeDef{
		"Parent": {
			Fields: map[string]string{
				"parent":        "Parent",
				"enabled_rules": "list<Rule>",
				"labels":        "set<Label>",
			},
		},
		"Rule": {
			Fields: map[string]string{
				"label":         "Label | nil",
				"exclude_label": "Label | nil",
			},
		},
		"Label": {},
	}
	ifaces.Root = &schema.Root{
		Kind: "type",
		Name: "Parent",
	}

	cases := []struct {
		name             string
		code             string
		wantTypeMismatch bool
	}{
		{
			name: "unguarded_c.label",
			code: `
|this: Parent| {
	this.parent.enabled_rules
		.filter(|c| this.labels.has(c.label));
}
`,
			wantTypeMismatch: true,
		},
		{
			name: "or_guard_on_c.label",
			code: `
|this: Parent| {
	this.parent.enabled_rules
		.filter(|c| is_nil(c.label) || this.labels.has(c.label));
}
`,
			wantTypeMismatch: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "type:Parent.test", Code: tc.code},
			})
			var gotTypeMismatch bool
			for _, d := range diags {
				if d.Code == CodeTypeMismatch {
					gotTypeMismatch = true
				}
			}
			if gotTypeMismatch != tc.wantTypeMismatch {
				t.Fatalf("got type-mismatch=%v, want %v; diags=%+v", gotTypeMismatch, tc.wantTypeMismatch, diags)
			}
		})
	}
}

func TestCheckAll_TypeEqGuardNarrowingBaseline(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Types = map[string]*schema.TypeDef{
		"User":  {},
		"Label": {},
	}

	cases := []struct {
		name             string
		code             string
		wantTypeMismatch bool
	}{
		{
			name: "control_unguarded_var",
			code: `
|u: (User | nil), s: set<User>| {
	s.add(u);
}
`,
			wantTypeMismatch: true,
		},
		{
			name: "bang_is_nil_and_var",
			code: `
|u: (User | nil), s: set<User>| {
	!is_nil(u) && s.add(u);
}
`,
			wantTypeMismatch: false,
		},
		{
			name: "type_eq_and_var",
			code: `
|u: (User | nil), s: set<User>| {
	type(u) == 'User' && s.add(u);
}
`,
			wantTypeMismatch: false,
		},
		{
			name: "type_eq_and_dotted_path",
			code: `
|uc: {user: (User | nil)}, s: set<User>| {
	type(uc.user) == 'User' && s.add(uc.user);
}
`,
			wantTypeMismatch: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "type:Container._get_users_list", Code: tc.code},
			})
			var gotTypeMismatch bool
			for _, d := range diags {
				if d.Code == CodeTypeMismatch {
					gotTypeMismatch = true
				}
			}
			if gotTypeMismatch != tc.wantTypeMismatch {
				t.Fatalf("got type-mismatch=%v, want %v; diags=%+v", gotTypeMismatch, tc.wantTypeMismatch, diags)
			}
		})
	}
}

func TestCheckAll_MapGetNarrowingBaseline(t *testing.T) {
	ifaces := testInterfaces()

	cases := []struct {
		name             string
		code             string
		wantTypeMismatch bool
	}{
		{
			name: "control_unguarded_get",
			code: `
c = |a: list<str>| {
	m = {
		x: 'hoi'
	};
	n = m.get('y');
	a.push(n);
};
`,
			wantTypeMismatch: false,
		},
		{
			name: "bang_is_nil_narrows_get",
			code: `
c = |a: list<str>| {
	m = {
		x: 'hoi'
	};
	n = m.get('y');
	if (!is_nil(n)) {
		a.push(n);
	};
};
`,
			wantTypeMismatch: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckAll(ifaces, []schema.Source{
				{Name: "test/bla.ti", Code: tc.code},
			})
			var gotTypeMismatch bool
			for _, d := range diags {
				if d.Code == CodeTypeMismatch {
					gotTypeMismatch = true
				}
			}
			if gotTypeMismatch != tc.wantTypeMismatch {
				t.Fatalf("got type-mismatch=%v, want %v; diags=%+v", gotTypeMismatch, tc.wantTypeMismatch, diags)
			}
		})
	}
}

func TestCheckAll_ModTypeClosureBindsThisToTargetType(t *testing.T) {
	ifaces := testInterfaces()
	ifaces.Types = map[string]*schema.TypeDef{
		"Container": {
			Fields: map[string]string{
				"assets":     "list<Asset>",
				"collectors": "set<Collector>",
			},
		},
		"Asset": {
			Fields: map[string]string{
				"collectors": "list<CollectorEntry>",
			},
		},
		"CollectorEntry": {
			Fields: map[string]string{
				"collector": "Collector",
			},
		},
		"Collector": {},
	}

	code := `
mod_type('Container', 'mod', '_apply_collector_display', |this| {
	used = this.assets;
	this.collectors = used;
});
`
	diags := CheckAll(ifaces, []schema.Source{
		{Name: "test/mod_type.ti", Code: code},
	})

	var gotUnknownProp, gotTypeMismatch bool
	for _, d := range diags {
		if d.Code == CodeUnknownProperty {
			gotUnknownProp = true
		}
		if d.Code == CodeTypeMismatch {
			gotTypeMismatch = true
		}
	}
	if gotUnknownProp {
		t.Fatalf("unexpected %s diagnostic on mod_type this: %+v", CodeUnknownProperty, diags)
	}
	if !gotTypeMismatch {
		t.Fatalf("expected %s diagnostic assigning list<Asset> to set<Collector>, got none (%+v)", CodeTypeMismatch, diags)
	}
}

func TestCheckAll_NewProcedureInputTypes(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "typed return is allowed on new_procedure",
			code: `
new_procedure('get_user', |id| -> (User) {
	User(id);
});
`,
		},
		{
			name: "untyped input params are allowed on new_procedure",
			code: `
new_procedure('echo', |payload| {
	payload;
});
`,
		},
		{
			name:     "schema type input param is rejected on new_procedure",
			code:     `new_procedure('bad', |u: User| { u; });`,
			wantCode: CodeNonMsgpackInput,
			wantMsg:  "non-msgpack input type",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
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

func TestCheckAll_ReduceReturnType(t *testing.T) {
	tests := []struct {
		name     string
		code     string
		wantCode string
		wantMsg  string
	}{
		{
			name: "reduce with explicit set<User> closure return infers set<User>",
			code: `
new_func('get_users', || -> (set<User>) {
	items = [];
	items.reduce(|i, o| -> (set<User>) {
		o;
	});
});
`,
		},
		{
			name: "reduce return mismatch is caught against typed procedure return",
			code: `
new_func('get_users', || -> (int) {
	items = [];
	items.reduce(|i, o| -> (set<User>) {
		o;
	});
});
`,
			wantCode: CodeReturnTypeMismatch, // or whatever your checker's return-mismatch code is
			wantMsg:  "set<User>",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ifaces := testInterfaces()
			diags := CheckAll(ifaces, []schema.Source{{Name: "test.ti", Code: tc.code}})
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
