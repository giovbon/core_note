declare module "tabulator-tables" {
  export class TabulatorFull {
    constructor(element: HTMLElement, options: Record<string, unknown>);
    on(event: string, callback: (...args: any[]) => void): void;
    getData(): unknown[];
    addRow(data: Record<string, unknown>): Promise<unknown>;
    setColumns(columns: unknown[]): void;
    updateColumnDefinition(field: string, definition: Record<string, unknown>): Promise<unknown>;
    replaceData(data: unknown[]): Promise<unknown>;
    destroy(): void;
  }
}
declare module "tabulator-tables/dist/css/tabulator_midnight.min.css";
