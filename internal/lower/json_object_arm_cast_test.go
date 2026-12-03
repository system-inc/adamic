package lower

import (
	"errors"
	"strings"
	"testing"
)

const jsonObjectArmTypes = `
type AdamicJsonRecoveryValue = string | number | boolean | null | AdamicJsonRecoveryValue[] | AdamicJsonRecoveryObject;
interface AdamicJsonRecoveryObject { [key: string]: AdamicJsonRecoveryValue | undefined; }
`

func TestJSONObjectArmKeepsSecondObjectStop(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(test, jsonObjectArmTypes+`
interface Other { readonly other: number }
function cast(value: AdamicJsonRecoveryValue | Other | undefined): AdamicJsonRecoveryObject {
    return value as AdamicJsonRecoveryObject;
}
`, ".ts")
	var notYet *NotYet
	if !errors.As(lowerSourceAsError, &notYet) || !strings.Contains(notYet.What, "which needs Array.isArray to tell") {
		test.Fatalf("want castArrayArm NotYet, got %v", lowerSourceAsError)
	}
}

func TestJSONObjectArmIsRefusedInA(test *testing.T) {
	test.Parallel()
	_, lowerSourceAsError := lowerSourceAs(test, jsonObjectArmTypes+`
function cast(value: AdamicJsonRecoveryValue | undefined): AdamicJsonRecoveryObject {
    return value as AdamicJsonRecoveryObject;
}
`, ".a")
	var refused *Refused
	if !errors.As(lowerSourceAsError, &refused) ||
		!strings.Contains(refused.What, "in .a whose checks no proof erases") {
		test.Fatalf("want .a's checked downcast refusal, got %v", lowerSourceAsError)
	}
}
