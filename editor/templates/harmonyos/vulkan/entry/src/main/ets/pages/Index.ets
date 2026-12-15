@Entry
@Component
struct Index {
  build() {
    Stack() {
      XComponent({ id: 'onix', type: XComponentType.SURFACE, libraryname: 'onix' })
        .width('100%')
        .height('100%')
    }
  }
}
