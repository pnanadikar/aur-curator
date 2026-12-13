// Package fixture is doccheck's test input. Names ending in Missing must
// be reported; every other name must not.
package fixture

// Documented is a documented type.
type Documented struct{}

type TypeMissing struct{}

type (
	// GroupedDocumented has its own comment in a type block.
	GroupedDocumented  int
	GroupedTypeMissing int
)

// Documented methods and functions.

// Method is documented.
func (Documented) Method() {}

func (Documented) MethodMissing() {}

func (*Documented) PointerMethodMissing() {}

// Generic is a documented generic type.
type Generic[T any] struct{}

func (Generic[T]) GenericMethodMissing() {}

// Pair is a documented type with two type parameters.
type Pair[K comparable, V any] struct{}

func (Pair[K, V]) PairMethodMissing() {}

// Func is documented.
func Func() {}

func FuncMissing() {}

// Block's comment documents every constant in it.
const (
	BlockA = 1
	BlockB = 2
)

const (
	// OwnComment has its own comment.
	OwnComment   = 1
	LineComment  = 2 // documented by its line comment
	ConstMissing = 3
)

// Single is a documented constant.
const Single = 1

const SingleMissing = 1

var VarMissing, VarAlsoMissing int

// Decoys: unexported, so never checked.
type unexported struct{}

func (unexported) Exported() {}

func helper() {}

const hidden = 1
