type PanelProps = {
    label: string;
    area: string;
    // The panel the keyboard is driving right now.
    focused?: boolean;
    children?: React.ReactNode;
};

export default function Panel({ label, area, focused, children }: PanelProps) {
    return (
        <section
            className={"panel" + (focused ? " focused" : "")}
            data-label={label}
            data-area={area}
            style={{ gridArea: area }}
        >
            <div className="panel-body">{children}</div>
        </section>
    );
}
