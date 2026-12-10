package parser

import "testing"

func TestObjectTypeMethodShorthand(t *testing.T) {
	source := `
type VueAppManager = {
    unmountCurrent(): void;
    mount(app: any, container: HTMLElement): void;
    getCurrentApp(): any;
    optional?(x: number): string;
};
`
	if _, err := ParseCode(source, "object-method-type.ts"); err != nil {
		t.Fatalf("parse object type methods: %v", err)
	}
}

func TestDeclareGlobalAndObjectTypeMethodShorthand(t *testing.T) {
	source := `
declare global {
    interface Window {
        vueAppManager?: {
            unmountCurrent(): void;
            mount(app: any, container: HTMLElement): void;
            getCurrentApp(): any;
        };
    }
}
export {};
`
	if _, err := ParseCode(source, "declare-global.ts"); err != nil {
		t.Fatalf("parse declare global: %v", err)
	}
}
