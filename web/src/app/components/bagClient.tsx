'use client'

import React, {JSX, useContext, useEffect, useState} from "react";
import {IsValidNote, NewEntryNotes, Note, NotesFormArea} from "@/app/components/formSubcomponents/notes";
import {
    AddCreatedTriColFunction,
    AllEntries,
    OnViewCreatorQuadCol,
    SplitAllEntries
} from "@/app/components/formSubcomponents/shared";
import ViewPageEntryID from "@/app/components/formSubcomponents/id";
import DateArea from "@/app/components/formSubcomponents/date";
import {BagData} from "@/app/components/bagServer";
import {
    InitialPicsEntries,
    IsValidPicWithNotesIncoming,
    NewPicWithNotesForm,
    PicWithNotesForm,
} from "@/app/components/formSubcomponents/picWithNotes";
import {InnocDisplay, TransfersOutDisplay} from "@/app/components/transferClient";
import {
    DisplayFormWrapper,
    DisplayInput,
    DoCreateRequest,
    DoMultipartImportRequest,
    DoUpdateMultipartRequest,
    ExistingRecentSelector,
    FlexedArea,
    FlexedSinglesGroup,
    ImportDisplayInput,
    ImportEntryFormWrapper,
    ListPageItems,
    ListPageTable,
    ListTableColumn,
    NewColumn,
    NewEntryFormWrapper,
    NewEntryInput,
    NumberToDateStr,
    OptionalArrayOfType,
    OptionalKey,
    OptionalSimpleKey,
    RequiredKey,
    resolveContamsFormData,
    resolvePicsFormData,
    SelectorWrapper,
    setFormFull,
} from "@/app/components/common";
import {
    DisposedDisplay,
    ErrorDisplay,
    GensFormDisplay,
    MostRecentImageDisplay,
    ParentDisplay,
    PicsDisplay
} from "@/app/components/formSubcomponents/commonClient";
import {KnownFruitableArea} from "@/app/components/formSubcomponents/knownFruitableArea";
import {SubstrateRecipeArea, SubstrateRecipeSelector} from "@/app/components/substrateRecipeClient";
import {
    ContaminationForm,
    ContamsDisplay,
    InitialContamState,
    IsValidContamination,
    NewContaminationForm
} from "@/app/components/formSubcomponents/contaminations";
import {GenerationInput} from "@/app/components/formSubcomponents/generationInput";
import {TopLevelImageSelector} from "@/app/components/formSubcomponents/imageSelector";
import ReaderWriterSelector, {
    WriteRfidOvcArea
} from "@/app/components/formSubcomponents/readerWriterButtons/readerSelector";
import {SubstrateRecipeData} from "@/app/components/substrateRecipeServer";
import {SpeciesData} from "@/app/components/speciesServer";
import {SaleArea} from "@/app/components/saleClient";
import {PcRunData, PcRunSelectorCloseable} from "@/app/components/pcRunServer";
import {ExistingSpeciesSubspeciesSelector, SpeciesSubspeciesArea} from "@/app/components/speciesClient";
import {SubstrateBatchArea} from "@/app/components/substrateBatchClient";
import {SliderOnlyIfUndefinedWithOpenButton} from "@/app/components/formSubcomponents/utils/slider";
import {SubstrateBatchData, SubstrateBatchSelectorCloseable} from "@/app/components/substrateBatchServer";
import TestAndValidate from "@/app/components/testing/untested";
import {AclDisplay, MarshalAcl, TogglableAreaWithDepth, UnmarshalAcl} from "@/app/components/accessControlClient";
import {ACL} from "@/app/components/accessControlServer";
import {EntryLinkWrapper} from "@/app/components/formSubcomponents/entryLink";
import {OnViewCreatorsQuadColArea, OvcForNewFruit} from "@/app/components/formSubcomponents/ovc";
import {InitialNotesState} from "@/app/components/formSubcomponents/initialState";
import {allCookies, CookiesContext} from "@/app/components/formSubcomponents/cookiesContext/cookies";
import {useQuery} from "@tanstack/react-query";
import {GetFilterSizes} from "@/app/components/formSubcomponents/server";
import {SelectorFor} from "@/app/components/selector";
import {PcRunArea} from "@/app/components/pcRunClient";
import {ActionTypes, useModalContext} from "@/app/components/formSubcomponents/modalContext/modal";
import {Button, MenuItem} from "@blueprintjs/core";
import {ItemPredicate, ItemRenderer, Select} from "@blueprintjs/select";

export function AssertBag(input: any): asserts input is BagData {
    if (typeof input !== 'object') {
        throw new Error('Input is not an object! Input is ' + typeof input);
    }
    // required simple keys
    const requiredSimpleKeys = new Map<string, string>([
        ['_id', 'string'],
        ['recipe', 'string'],
        ['filterSize', 'string'],
        ['creationDate', 'number'],
        ['lastUpdated', 'number'],
    ])
    for (const [key, expType] of requiredSimpleKeys) {
        if (!(key in input && typeof input[key] === expType)) {
            throw new Error('Bag assertion failure: ' + key + 'was not type ' + expType + '. Was ' + (typeof input[key]));
        }
    }

    // optional simple keys
    const optionalSimpleKeys = new Map<string, string>([
        ['pcRun', 'string'],
        ['genSpore', 'number'],
        ['genFruitOrSpore', 'number'],
        ['sealDate', 'number'],
        ['knownFruitable', 'boolean'],
        ['species', 'string'],
        ['subspecies', 'string'],
        ['innoc', 'string'],
        ['parentType', 'string'],
        ['parent', 'string'],
        ['sale', 'string'],
        ['substrateBatch', 'string'],
        ['disposed', 'number'],
        ['wetness', 'number'],
    ])
    for (const [key, expType] of optionalSimpleKeys) {
        if (!OptionalSimpleKey(key, input, expType)) {
            throw new Error('Bag assertion failure: optional key ' + key + ' was not valid');
        }
    }
    // complex required keys
    const complexRequiredKeys = new Map<string, (v: any) => boolean>([
        //['acl', IsValidAcl],
    ])
    for (const [key, validator] of complexRequiredKeys) {
        if (!RequiredKey(key, input, validator)) {
            throw new Error('Bag assertion failure: required key ' + key + ' was not valid');
        }
    }
    // complex optional keys
    const complexOptionalKeys = new Map<string, (v: any) => boolean>([
        ['mostRecentImage', IsValidPicWithNotesIncoming],
    ])
    for (const [key, validator] of complexOptionalKeys) {
        if (!OptionalKey(key, input, validator)) {
            throw new Error('Bag assertion failure: optional key ' + key + ' was not valid');
        }
    }
    // complex optional array keys
    const complexOptionalArrayKeys = new Map<string, (v: any) => boolean>([
        ['transfersOut', (item) => {
            return typeof item === 'string'
        }],
        ['pics', IsValidPicWithNotesIncoming],
        ['contamination', IsValidContamination],
        ['flushes', IsValidPicWithNotesIncoming],
        ['notes', IsValidNote],
    ])
    for (const [key, validator] of complexOptionalArrayKeys) {
        if (!OptionalArrayOfType(key, input, validator)) {
            throw new Error('Bag assertion failure: optional array key ' + key + ' was not valid');
        }
    }
    // Unmarshal ACL
    if (!('acl' in input)) {
        throw 'ACL missing from input in asserter'
    }
    input.acl = UnmarshalAcl(input.acl)
    return
}

export default function BagDisplay(
    {
        readonly, data, headerLevel, isTopLevel
    }: DisplayInput<BagData>) {
    const {dispatch} = useModalContext();
    const [initial, setInitial] = useState(data)

    const [knownFruitable, setKnownFruitable] = useState(initial.knownFruitable)
    const [sale, setSale] = useState(initial.sale)
    const [transfersOut, setTransfersOut] = useState(initial.transfersOut || [])
    const [disposed, setDisposed] = useState(initial.disposed)
    const [notes, setNotes] = useState<AllEntries<Note>>(InitialNotesState(initial.notes))
    const [wetness, setWetness] = useState(initial.wetness)
    const [writeTagTo, setWriteTagTo] = useState<string | undefined>()
    // ItemsWithPics
    const [pics, setPics] = useState<SplitAllEntries<PicWithNotesForm, NewPicWithNotesForm>>(InitialPicsEntries(initial.pics))
    const [contams, setContams] = useState<SplitAllEntries<ContaminationForm, NewContaminationForm>>(InitialContamState(initial.contamination))
    const [flushes, setFlushes] = useState<SplitAllEntries<PicWithNotesForm, NewPicWithNotesForm>>(InitialPicsEntries(initial.flushes))
    const [err, setErr] = useState<string | undefined>()
    const [acl, setAcl] = useState<ACL>(initial.acl)
    const filterSizeArea = (filterSize: string, headerLevel?: number) => {
        return <div>
            <div>{"Filter Size: " + filterSize}</div>
        </div>
    }
    const updateInitial = (updated: BagData) => {
        setInitial(updated)
        setWetness(updated.wetness)
        setKnownFruitable(updated.knownFruitable)
        setSale(updated.sale)
        setTransfersOut(updated.transfersOut || [])
        setDisposed(updated.disposed)
        setNotes(InitialNotesState(updated.notes))
        setPics(InitialPicsEntries(updated.pics))
        setContams(InitialContamState(updated.contamination))
        setFlushes(InitialPicsEntries(updated.flushes))
        setAcl(updated.acl)
        setErr(undefined)
    }
    const cookies = useContext(CookiesContext)
    const bagSubmit = () => {
        const formData = new FormData()
        const dataObj: any = {
            wetness: wetness,
            knownFruitable: knownFruitable,
            disposed: disposed,
            notes: notes,
            writeTagTo: writeTagTo,
            acl: MarshalAcl(acl),
        }
        try {
            // Pics
            const picsInfo = resolvePicsFormData(pics)
            const newImages = picsInfo.images
            dataObj.images = picsInfo.obj
            // Contams
            const contamsInfo = resolveContamsFormData(contams)
            const newContams = contamsInfo.images
            dataObj.contams = contamsInfo.obj
            // Flushes
            const flushesInfo = resolvePicsFormData(flushes)
            const newFlushes = flushesInfo.images
            dataObj.flushes = flushesInfo.obj
            // Set data on form
            setFormFull(formData, dataObj, newImages, newContams, newFlushes)
        } catch (caught: any) {
            setErr(JSON.stringify(caught))
            return
        }
        DoUpdateMultipartRequest("bag", initial._id, formData, AssertBag, allCookies(cookies))
            .then(v => {
                updateInitial(new BagData(v))
                dispatch({
                    type: ActionTypes.SET_MODAL_INFO, payload: {
                        header: "Update Success",
                        text: "entry updated successfully",
                        isErr: false
                    }
                })
            })
            .catch(e => {
                setErr("failed to update initial: " + JSON.stringify(e))
                dispatch({
                    type: ActionTypes.SET_MODAL_INFO, payload: {
                        header: "Update Failed",
                        text: "failed to update: " + JSON.stringify(e),
                        isErr: true
                    }
                })
            })
    }
    const isInnoculated = () => {
        return initial.species !== undefined
    }
    const ovcs: () => OnViewCreatorQuadCol[] = () => {
        const innoculated = isInnoculated()
        const disp = initial.disposed !== undefined
        return (!disp) ? [
            ...((innoculated) ? [OvcForNewFruit(initial._id, "bag", allCookies(cookies))] : []),
            WriteRfidOvcArea(initial._id),
            ...((innoculated) ? [
                {
                    txt: "Create Spore Print (+fruit)",
                    newCreationArea: (onCreate: AddCreatedTriColFunction) => {
                        return <TestAndValidate
                            todos={["not implemented yet, should also create fruit!", "Do MUCH later. Shortcut"]}>
                            <div>{"Not yet implemented!"}</div>
                        </TestAndValidate>
                    },
                    needsTesting: true,
                },
                {
                    txt: "Create Spore Swab (+fruit)",
                    newCreationArea: (onCreate: AddCreatedTriColFunction) => {
                        return <TestAndValidate
                            todos={["not implemented yet, should also create fruit!", "Do MUCH later. Shortcut"]}>
                            <div>{"Not yet implemented!"}</div>
                        </TestAndValidate>
                    },
                    needsTesting: true,
                }
            ] : [])
        ] : []
    }
    return (
        <DisplayFormWrapper entryType={"bag"}>
            <ErrorDisplay err={err}/>
            <ViewPageEntryID props={{id: data._id, txt: "Bag", entryType: "bag"}}/>
            <OnViewCreatorsQuadColArea OnViewCreators={ovcs()} readonly={readonly}/>
            <MostRecentImageDisplay data={initial.mostRecentImage}/>
            <FlexedArea>
                <FlexedSinglesGroup>
                    <PcRunArea binaryId={initial.pcRun}/>
                    <SubstrateRecipeArea id={data.recipe} readonly={true}
                                         txt={"Substrate recipe: "}/>{/* TODO: hover styling?*/}
                    <SubstrateBatchArea id={data.substrateBatch} txt={"Substrate batch: "}/>{/* TODO: hover styling?*/}
                    {filterSizeArea(initial.filterSize)}
                </FlexedSinglesGroup>
                <FlexedSinglesGroup>
                    <DateArea pre={"PC Date: "} readonly={true} when={initial.creationDate}/>
                    <DateArea pre={"Seal Date: "} readonly={true} when={initial.sealDate}/>
                    <DateArea pre={"Last Updated: "} readonly={true} when={initial.lastUpdated}/>
                    <DisposedDisplay initial={initial.disposed} setDisposedOnParent={setDisposed} readonly={readonly}/>
                </FlexedSinglesGroup>
                {isInnoculated() && <FlexedSinglesGroup>
                    <KnownFruitableArea initial={initial.knownFruitable} doSelect={setKnownFruitable}
                                        readonly={readonly}
                                        headerLevel={headerLevel}/>
                    <SaleArea sale={initial.sale} setSale={setSale} readonly={readonly} canCreateSale={true}/>
                </FlexedSinglesGroup>}
                <FlexedSinglesGroup>
                    {isInnoculated() && <GensFormDisplay gensSinceSpore={initial.genSpore}
                                                         gensSinceFruitOrSpore={initial.genFruitOrSpore}/>}
                    {(initial.wetness || readonly) ?
                        <WetnessDisplay data-testid="wetness-display" value={initial.wetness}/> :
                        <SliderOnlyIfUndefinedWithOpenButton data-testid="wetness-display" text={"Wetness"}
                                                             defaultValue={5} onChange={setWetness}/>}
                </FlexedSinglesGroup>
                {isInnoculated() && <FlexedSinglesGroup>
                    <SpeciesSubspeciesArea species={initial.species} subspecies={initial.subspecies}/>
                    <ParentDisplay parent={initial.parent} parentType={initial.parentType}/>
                    <InnocDisplay innoc={initial.innoc}/>
                </FlexedSinglesGroup>}
            </FlexedArea>

            {isInnoculated() && <TransfersOutDisplay thisId={initial._id}
                                                     thisEntryType={"bag"} /*validTypesTo={["plate"]} TODO: on go side*/
                                                     transfersOut={initial.transfersOut}
                                                     requireConfirmation={true/* TODO: ok?*/}
                                                     allowNewTransferCreation={true}/>}
            <PicsDisplay pix={initial.pics || []} readonly={readonly} updateParent={setPics}/>{/* Pics */}
            {/* Flushes */}
            {isInnoculated() && <PicsDisplay pix={initial.flushes || []} readonly={readonly}
                                             updateParent={setFlushes} addButtonText={"Create New Flush"}
                                             sectionHeader={"Flushes: "}/>}

            <ContamsDisplay initial={initial.contamination || []} updateParent={setContams}
                            readonly={readonly} headerLevel={headerLevel}/>
            <NotesFormArea readonly={readonly} initial={initial.notes} updateParent={setNotes}/>
            <TogglableAreaWithDepth startOpen={false} openTxt={"view permissions"} closeTxt={"minimize perms area"}>
                <AclDisplay initial={initial.acl} readonly={readonly} updateParent={setAcl}/>
            </TogglableAreaWithDepth>
            {readonly ? null : <button className={"bottomButton greenButton"} onClick={(e) => {
                e.stopPropagation();
                bagSubmit()
            }}>{"Update"}</button>}
        </DisplayFormWrapper>
    )
}

export function WetnessDisplay({value, text}: { value?: number, text?: string }) {
    return <div data-testid="wetness-display"
                role={"status"}>{(text || "Wetness") + ": " + (value ? value + "/10" : "unknown")}</div>
}

// const filterSizeSelector = (setFilterSize: (f?: string) => void, filterSize?: string) => {
//     return <div className={"centerH medGapTop"}>
//         {"Filter size: "}<FilterSizeSelector onSelect={setFilterSize} current={filterSize}/>{/* TODO: ensure working!*/}
//     </div>
// }

export function NewBagForm({handlers, substrateBatchIn, pcRunIn}: {
    handlers: NewEntryInput<BagData>,
    pcRunIn?: PcRunData,
    substrateBatchIn?: SubstrateBatchData,
}) {
    const {dispatch} = useModalContext();
    // Required defined
    const [substrateBatch, setSubstrateBatch] = useState(substrateBatchIn)
    const [pcRun, setPcRun] = useState<PcRunData | undefined>(pcRunIn)
    const [filterSize, setFilterSize] = useState<string | undefined>()
    // Optional
    const [wetness, setWetness] = useState<number | undefined>(undefined)
    const [notes, setNotes] = useState<Note[]>([])
    const [writeTagTo, setWriteTagTo] = useState<string | undefined>()
    const [err, setErr] = useState<string | undefined>()
    const cookies = useContext(CookiesContext)
    const newBagSubmit = () => {
        if (pcRun === undefined) {
            setErr("PC Run cannot be undefined!");
            return
        }
        if (filterSize === undefined) {
            setErr("Filter Size cannot be undefined!");
            return
        }
        if (substrateBatch === undefined) {
            setErr("Substrate batch cannot be undefined!");
            return
        }
        const body: any = {
            substrateBatch: substrateBatch._id,
            wetness: wetness,
            pcRun: pcRun._id,
            filterSize: filterSize,
            notes: notes,
            writeTagTo: writeTagTo,
        }
        DoCreateRequest("bag", body, AssertBag, allCookies(cookies))
            .then(v => {
                handlers.onCreate ? handlers.onCreate(new BagData(v)) : console.log("no onCreate provided")
                dispatch({
                    type: ActionTypes.SET_MODAL_INFO, payload: {
                        header: "Create Success",
                        text: "entry created successfully",
                        isErr: false
                    }
                })
            })
            .catch(e => {
                setErr(JSON.stringify(e))
                dispatch({
                    type: ActionTypes.SET_MODAL_INFO, payload: {
                        header: "Create Failure",
                        text: "entry failed to create: " + JSON.stringify(e),
                        isErr: true
                    }
                })
            })
    }
    return (
        <NewEntryFormWrapper entryType={"bag"} isTopLevel={handlers.isTopLevel}>
            <ErrorDisplay err={err}/>
            <div>{"Creating Bag: "}</div>
            {substrateBatchIn !== undefined &&
                <SubstrateBatchSelectorCloseable txt={"Substrate Batch"} doSelect={setSubstrateBatch}
                                                 allowCreation={handlers.isTopLevel} creatorInPage={false}/>}
            <SliderOnlyIfUndefinedWithOpenButton defaultValue={5} onChange={setWetness}/>
            {pcRunIn === undefined && // TODO: Show pc run if already exists?
                <PcRunSelectorCloseable doSelect={setPcRun} creatorInPage={true} allowCreation={true}/>}
            <div className={"centerH medGapTop"}>
                {"Filter size: "}<FilterSizeSelector onSelect={setFilterSize}
                                                     current={filterSize}/>
            </div>
            <NewEntryNotes setNotes={setNotes}/>
            {/* Write tag area */}
            <ReaderWriterSelector txt={"Write to: "} onSelect={setWriteTagTo}/>
            {/* SUBMIT AREA */}
            <button className={"greenButton buttonFullWidth"} onClick={e => {
                e.stopPropagation()
                newBagSubmit()
            }}>{"Create New Bag"}</button>
        </NewEntryFormWrapper>
    )
}

export function BagImportDisplay({headerLevel}: ImportDisplayInput) {
    const {dispatch} = useModalContext();
    // Required
    const [sealDate, setSealDate] = useState<number>(0)
    const [species, setSpecies] = useState<SpeciesData | undefined>(undefined)
    const [recipe, setRecipe] = useState<SubstrateRecipeData | undefined>(undefined)
    const [filterSize, setFilterSize] = useState<string | undefined>(undefined)
    // Optional
    const [subspecies, setSubspecies] = useState<string | undefined>(undefined)
    const [wetness, setWetness] = useState<number | undefined>(undefined)
    const [generation, setGeneration] = useState<number | undefined>(1)
    const [knownFruitable, setKnownFruitable] = useState<boolean | undefined>(undefined)
    const [imageFile, setImageFile] = useState<File | undefined>(undefined)
    const [notes, setNotes] = useState<Note[]>([])
    const [writeTagTo, setWriteTagTo] = useState<string | undefined>(undefined)
    const [err, setErr] = useState<string | undefined>(undefined)
    const cookies = useContext(CookiesContext)
    useEffect(() => {
        // Set initial seal date on first load
        setSealDate(Date.now())
    }, [])
    const submitImportBag = () => {
        const reqd = new Map<string, any>([
            ['recipe', recipe],
            ['filterSize', filterSize],
        ])
        for (const [key, val] of reqd) {
            if (!val) {
                setErr(key + " must be defined!");
                return
            }
        }
        const formData = new FormData()
        const dataObj: any = {
            creationDate: sealDate,
            recipe: recipe?._id, // MUST EXIST
            filterSize: filterSize,
            // optional
            species: species?._id,
            subspecies: subspecies,
            generation: generation,
            knownFruitable: knownFruitable,
            wetness: wetness,
            notes: notes,
            writeTagTo: writeTagTo,
        }
        formData.set("data", JSON.stringify(dataObj))
        imageFile && formData.set("img", imageFile, "img")
        const dispatchUpdate = (isErr: boolean, text: string) => {
            if (isErr) {
                dispatch({
                    type: ActionTypes.SET_MODAL_INFO, payload: {
                        header: "Creation failed",
                        text: text,
                        isErr: true
                    }
                })
            } else {
                dispatch({
                    type: ActionTypes.SET_MODAL_INFO, payload: {
                        header: "Creation successful",
                        text: text,
                        isErr: false
                    }
                })
            }
        }
        DoMultipartImportRequest(formData, "bag", AssertBag, setErr, allCookies(cookies), dispatchUpdate)
    }
    return <ImportEntryFormWrapper entryType={"bag"}>
        {/* Required Fields */}
        <ErrorDisplay err={err}/>
        <DateArea pre={"Seal Date: "} when={sealDate} updateParent={setSealDate} readonly={false}/>
        <SelectorWrapper current={recipe} title={"Recipe"} nameFunc={(v: SubstrateRecipeData) => v._id}>
            <SubstrateRecipeSelector doSelect={setRecipe} allowCreate={false} creatorInPage={false}/>
        </SelectorWrapper>
        <div className={"centerH medGapTop"}>
            {"Filter size: "}<FilterSizeSelector onSelect={setFilterSize}
                                                 current={filterSize}/>{/* TODO: ensure working!*/}
        </div>
        <SliderOnlyIfUndefinedWithOpenButton defaultValue={5} onChange={setWetness}/>
        <NewEntryNotes setNotes={setNotes}/>
        {/* Species required, subspecies optional*/}
        <ExistingSpeciesSubspeciesSelector doSelectSpecies={setSpecies} doSelectSubspecies={setSubspecies}/>
        {/* Other Optional fields*/}
        {species && <><GenerationInput updateParent={setGeneration}/>
            <TestAndValidate todos={["default to unknown?"]}>
                <KnownFruitableArea doSelect={setKnownFruitable}/>
            </TestAndValidate></>}

        <TopLevelImageSelector updateParent={setImageFile} buttonText={"Upload image"}/>
        <ReaderWriterSelector txt={"Write to: "} defaultOption={"none"} onSelect={setWriteTagTo}/>
        <button onClick={submitImportBag} className={"greenButton bottomButton"}>{"Submit"}</button>
    </ImportEntryFormWrapper>
}

export function BagListPageTable({data, onClick, withLink}: ListPageItems<BagData>) {
    let cols: ListTableColumn<BagData>[] = [
        NewColumn("ID", (v) => v._id, true),
        NewColumn("Created", (v) => {
            return NumberToDateStr(v.creationDate)
        }, true),
        NewColumn("Updated", (v) => {
            return NumberToDateStr(v.lastUpdated)
        }, true),
        NewColumn("Species", (v) => v.species || "", true),
        NewColumn("Subspec.", (v) => v.subspecies || ""),
    ]
    if (withLink) {
        cols = [...cols, NewColumn("Link", (v: BagData) => {
            return <EntryLinkWrapper props={{entry: v, openInNewTab: true}}>
                <button className={"basicButtonSmall"}>{"View"}</button>
            </EntryLinkWrapper>
        })]
    }
    return <ListPageTable cols={cols} data={data} onClick={onClick} newClass={v => {
        return new BagData(v)
    }}/>
}

export function BagSelectorTable({data, onClick}: ListPageItems<BagData>) {
    return <BagListPageTable data={data} onClick={onClick} withLink={true}/>
}

export function BagSelector(
    {
        doSelect,
        allowCreate,
        hideDisposed
    }: {
        doSelect: (val: BagData | undefined) => void,
        allowCreate?: boolean
        hideDisposed?: boolean
    }) {
    const table = (items: BagData[]): JSX.Element => {
        return <BagSelectorTable data={items} onClick={doSelect}/>
    }

    return <ExistingRecentSelector entryType={"bag"} entryTypes={"bags"} doSelect={doSelect} asserter={AssertBag}
                                   table={table} hideDisposed={hideDisposed}>
        {allowCreate && <NewBagForm handlers={{onCreate: doSelect, isTopLevel: false}}/>}
    </ExistingRecentSelector>
}

export interface FilterSize {
    k: string;
    v: string;
}

const renderFilterSize: ItemRenderer<FilterSize> = (fs, {handleClick, handleFocus, modifiers, query}) => {
    if (!modifiers.matchesPredicate) {
        return null;
    }
    return (
        <MenuItem
            active={modifiers.active}
            disabled={modifiers.disabled}
            key={fs.k}
            label={fs.k} // TODO: ok?
            onClick={handleClick}
            onFocus={handleFocus}
            roleStructure="listoption"
            text={`${fs.v}`}
        />
    );
};

const filterFilters: ItemPredicate<FilterSize> = (query, fs, _index, exactMatch) => {
    const normalizedTitle = fs.k;
    const normalizedQuery = query.toLowerCase();

    if (exactMatch) {
        return normalizedTitle === normalizedQuery;
    } else {
        return `${fs.k}`.indexOf(normalizedQuery) >= 0; // TODO: ok?
    }
};


// export interface Option<T>{
//     value: T;
//     label: string;
// }
// interface ApiOptionsSelectProps<T> {
//     value: Option<T> | null;
//     onChange: (option: Option<T>) => void;
//     disabled?: boolean;
// }
// async function fetchOptions(): Promise<Option<string>[]> {
//     const fsMap = await GetFilterSizes()
//     return fsMap.entries().toArray().map(([k,v]):Option<string>=>{
//         return {label:k,value:v}
//     })
//
// }
//
// const OptionSelect = Select<Option<string>>;
// export function ApiOptionsSelect({ value, onChange, disabled }: ApiOptionsSelectProps<string>) {
//     const { data: options, isLoading, isError } = useQuery({
//         queryKey: ['options'],
//         queryFn: fetchOptions,
//     });
//
//     return (
//         <OptionSelect
//             items={options ?? []}
//             filterable={false}
//             disabled={disabled || isLoading || isError}
//             itemRenderer={(option, { handleClick, modifiers }) => (
//                 <MenuItem
//                     key={option.value}
//                     text={option.label}
//                     active={modifiers.active}
//                     selected={value?.value === option.value}
//                     onClick={handleClick}
//                 />
//             )}
//             onItemSelect={(option) => onChange(option)}
//             noResults={<MenuItem disabled text="No options found" />}
//         >
//             <Button
//                 text={isLoading ? 'Loading...' : value ? value.label : 'Select an option'}
//                 rightIcon="double-caret-vertical" // TODO: ????
//                 disabled={disabled || isLoading || isError}
//             />
//         </OptionSelect>
//     );
// }

export function FilterSizeSelector( // TODO: validate works properly
    {current, onSelect}: {
        current?: string,
        onSelect?: (ab?: string) => void
    }) {
    const {isPending, error, data} = useQuery({
        queryKey: ['filterSizes'],
        queryFn: GetFilterSizes,
    })
    if (isPending || error !== null) {
        return <div>{isPending ? "FILTER SIZE SELECTOR LOADING" : "FILTER SIZE SELECTOR ERROR: " + error.message}</div>
    }

    const [selectedFS, setSelectedFS] = React.useState<FilterSize | undefined>();
    const onSizeSelect = (fs?: FilterSize) => {
        if (onSelect) {
            setSelectedFS(fs)
            onSelect(fs ? fs.v : undefined) // TODO: v ok?
        }
    }
    const handleKeyDown = (e: React.KeyboardEvent<HTMLElement>) => {
        if (e.key === "Escape") {
            e.stopPropagation();
            onSizeSelect(undefined);
        }
    }
    const itemsForData = ():FilterSize[]=>{
        return data.entries().map((ks): FilterSize => { // TODO: has to be a better way to do this
            return {k: ks[0], v: ks[1]}
        }).toArray()
    }
    return (
        <Select<FilterSize>
            items={itemsForData()}
            disabled={onSelect === undefined}
            itemPredicate={filterFilters}
            scrollToActiveItem={true}
            itemRenderer={renderFilterSize}
            noResults={<MenuItem disabled={true} text="No results." roleStructure="listoption"/>}
            onItemSelect={onSizeSelect}
        >
            <Button
                text={selectedFS?.k ?? "Select a filter size"}
                endIcon="double-caret-vertical"
                onKeyDown={handleKeyDown}/>
        </Select>
    );
}

// export function FilterSizeSelector(
//     {current, onSelect}: {
//         current?: string,
//         onSelect?: (ab?: string) => void
//     }) {
//     const {isPending, error, data} = useQuery({
//         queryKey: ['filterSizes'],
//         queryFn: GetFilterSizes,
//     })
//     if (isPending || error !== null) {
//         return <div>{isPending ? "FILTER SIZE SELECTOR LOADING" : "FILTER SIZE SELECTOR ERROR: " + error.message}</div>
//     }
//     return <SelectorFor disabled={onSelect === undefined} options={["", ...data.keys()]} initial={current || ""}
//                         updateParent={(s) => {
//                             if (s === "") {
//                                 onSelect && onSelect(undefined)
//                             }
//                             onSelect && onSelect(s as string)
//                         }
//                         }/>
// }
